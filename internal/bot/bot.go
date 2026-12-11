// Package bot wires the interactions to the store, the timers and Discord.
package bot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"tally-bot/internal/button"
	"tally-bot/internal/card"
	"tally-bot/internal/command"
	"tally-bot/internal/group"
	"tally-bot/internal/hook"
	"tally-bot/internal/logging"
	"tally-bot/internal/recover"
	"tally-bot/internal/rules"
	"tally-bot/internal/scheduler"
	"tally-bot/internal/store"
	"tally-bot/internal/suggest"
)

// RoleHeadroom is the role count at which creation is refused; Discord caps at 250.
const RoleHeadroom = 240

var errRoleCap = errors.New("this server is too close to Discord's 250-role limit")

// API is the REST surface the bot uses.
type API interface {
	GetRoles(guild snowflake.ID, opts ...rest.RequestOpt) ([]discord.Role, error)
	CreateRole(guild snowflake.ID, role discord.RoleCreate, opts ...rest.RequestOpt) (*discord.Role, error)
	DeleteRole(guild, role snowflake.ID, opts ...rest.RequestOpt) error
	AddMemberRole(guild, user, role snowflake.ID, opts ...rest.RequestOpt) error
	RemoveMemberRole(guild, user, role snowflake.ID, opts ...rest.RequestOpt) error
	CreateMessage(channel snowflake.ID, m discord.MessageCreate, opts ...rest.RequestOpt) (*discord.Message, error)
	UpdateMessage(channel, message snowflake.ID, m discord.MessageUpdate, opts ...rest.RequestOpt) (*discord.Message, error)
	CreateDMChannel(user snowflake.ID, opts ...rest.RequestOpt) (*discord.DMChannel, error)
	GetMessages(channel, around, before, after snowflake.ID, limit int, opts ...rest.RequestOpt) ([]discord.Message, error)
	UpdateInteractionResponse(app snowflake.ID, token string, m discord.MessageUpdate, opts ...rest.RequestOpt) (*discord.Message, error)
	SendTyping(channel snowflake.ID, opts ...rest.RequestOpt) error
	GetAuditLog(guild, user snowflake.ID, action discord.AuditLogEvent, before, after snowflake.ID, limit int, opts ...rest.RequestOpt) (*discord.AuditLog, error)
}

// Suggester proposes create-modal defaults from recent chat.
type Suggester interface {
	Suggest(ctx context.Context, msgs []suggest.Message) (suggest.Result, error)
}

// SuggestBudget is how long /ping create waits for a suggestion; Discord
// wants the modal within 3 s of the command and nothing can follow a defer.
const SuggestBudget = 2500 * time.Millisecond

// Bot serialises every change behind one lock: the store is not concurrent.
type Bot struct {
	mu    sync.Mutex
	api   API
	st    *store.Store
	clock scheduler.Clock
	sched *scheduler.Scheduler
	only  []snowflake.ID // see Restrict
	cmd   command.Path   // where the create command lives

	sg    Suggester       // nil: suggestions off
	buf   *suggest.Buffer // recent messages, memory only
	fetch int             // history size for a channel the buffer has not seen

	hook     hook.Sender // nil: nobody is told when the bot is addressed
	hookOnly []snowflake.ID
	limiter  *hook.Limiter
	botWatch *hook.BotWatch
	chimes   *hook.ChimeWatch
	typing   *typer // shows the bot typing once an alarm is raised
	// nil: mentions and chimes are alarms for the manager; else the bot runs
	// the cleanroom on them itself
	cleanroom *cleanroom

	music *musicLinks // nil: music links are ignored

	parent ParentOf // nil: threads count only by their own id

	rules  atomic.Pointer[rules.Rules] // nil: the Restrict and Enable lists decide; swapped live by ReplaceRules
	locate Locate
	dir    Directory // nil: the DM launch picker is off

	perms     Perms      // nil: channel permissions are not checked
	rulesPath string     // "": the settings panel is off
	editMu    sync.Mutex // one rules edit at a time
}

func New(api API, st *store.Store, clock scheduler.Clock) *Bot {
	b := &Bot{api: api, st: st, clock: clock, sched: scheduler.New(clock), cmd: command.Path{Top: command.DefaultName}}
	b.typing = newTyper(func(c snowflake.ID) error { return api.SendTyping(c) }, clock)
	return b
}

// SetCommand sets where the create command is routed.
func (b *Bot) SetCommand(p command.Path) { b.cmd = p }

func endKey(role snowflake.ID) string { return "end:" + role.String() }

func remindKey(role, user snowflake.ID) string {
	return "remind:" + role.String() + ":" + user.String()
}

// Arm schedules the expiry of g and its reminders.
func (b *Bot) Arm(g group.Group) {
	b.sched.At(endKey(g.Role), g.EndsAt, func() { b.Expire(g.Role) })
	for _, r := range g.Reminders {
		b.armReminder(g, r)
	}
}

func (b *Bot) armReminder(g group.Group, r group.Reminder) {
	b.sched.At(remindKey(g.Role, r.User), g.EndsAt.Add(-r.Lead), func() { b.remind(g.Role, r.User) })
}

// Expire ends the group: the card goes grey, the role goes away. Repeat calls
// do nothing. A role that fails to delete stays stored for the orphan sweep.
func (b *Bot) Expire(role snowflake.ID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	g, ok := b.st.Group(role)
	if !ok {
		return
	}
	log := slog.With(logging.KeyGuild, g.Guild, logging.KeyRole, role)
	b.sched.Cancel(endKey(role))
	for _, r := range g.Reminders {
		b.sched.Cancel(remindKey(role, r.User))
	}
	if err := b.st.DropGroup(role); err != nil {
		log.Error("drop group", logging.KeyErr, err)
		return
	}
	if _, err := b.api.UpdateMessage(g.Channel, g.Message, card.Update(g, true)); err != nil &&
		!rest.IsJSONErrorCode(err, rest.JSONErrorCodeUnknownMessage, rest.JSONErrorCodeUnknownChannel) {
		log.Warn("grey out card", logging.KeyErr, err)
	}
	if err := b.api.DeleteRole(g.Guild, role); err != nil && !rest.IsJSONErrorCode(err, rest.JSONErrorCodeUnknownRole) {
		log.Warn("delete role, left for the sweep", logging.KeyErr, err)
		return
	}
	if err := b.st.Forget(role); err != nil {
		log.Error("forget role", logging.KeyErr, err)
	}
	log.Info("group ended")
}

// Sweep deletes orphaned roles and, in each guild, stray roles the bot made
// (see recover.Strays), then ends every group whose expiry passed. self is
// the bot's user id, 0 if unknown.
func (b *Bot) Sweep(self snowflake.ID, guilds ...snowflake.ID) {
	b.mu.Lock()
	recover.Orphans(b.st, b.api)
	for _, g := range guilds {
		recover.Strays(b.st, b.api, self, g)
	}
	var due []snowflake.ID
	now := b.clock.Now()
	for _, g := range b.st.Groups() {
		if !g.EndsAt.After(now) {
			due = append(due, g.Role)
		}
	}
	b.mu.Unlock()
	for _, role := range due {
		b.Expire(role)
	}
}

func (b *Bot) remind(role, user snowflake.ID) {
	b.mu.Lock()
	defer b.mu.Unlock()
	g, ok := b.st.Group(role)
	if !ok {
		return
	}
	g.Remind(user, 0)
	if err := b.st.PutGroup(g); err != nil {
		slog.Error("clear reminder", logging.KeyRole, role, logging.KeyErr, err)
	}
	log := slog.With(logging.KeyRole, role, logging.KeyUser, user)
	dm, err := b.api.CreateDMChannel(user)
	if err != nil {
		log.Warn("open dm", logging.KeyErr, err)
		return
	}
	text := fmt.Sprintf("**%s** ends %s: %s", g.Name,
		discord.FormattedTimestampMention(g.EndsAt.Unix(), discord.TimestampStyleRelative),
		discord.MessageURL(g.Guild, g.Channel, g.Message))
	if _, err := b.api.CreateMessage(dm.ID(), discord.MessageCreate{Content: text}); err != nil {
		log.Warn("send reminder", logging.KeyErr, err)
	}
}

func ephemeral(text string) discord.MessageCreate {
	return discord.MessageCreate{Content: text, Flags: discord.MessageFlagEphemeral}
}

var testOnly = notice("Not available here", "Only the test thread for now.")

// Restrict limits the bot to these channel or thread IDs; none means everywhere.
func (b *Bot) Restrict(ids ...snowflake.ID) { b.only = ids }

// Allowed reports whether the bot may act in channel.
func (b *Bot) Allowed(channel snowflake.ID) bool {
	return b.modeIn(rules.PingGroups, channel).On()
}

// gate lets an interaction in the allowed channels through; anywhere else it
// answers ephemerally and returns false, so nothing else happens.
func (b *Bot) gate(channel snowflake.ID, reply func(discord.MessageCreate, ...rest.RequestOpt) error) bool {
	if b.Allowed(channel) {
		return true
	}
	if err := reply(ephemeral(testOnly)); err != nil {
		slog.Warn("answer outside test thread", logging.KeyErr, err)
	}
	return false
}

// EnableSuggest turns on suggestions: s answers, buf holds the last n messages
// per channel (fed by OnMessage).
func (b *Bot) EnableSuggest(s Suggester, buf *suggest.Buffer, n int) {
	b.sg, b.buf, b.fetch = s, buf, n
}

// OnMessage buffers a guild message for the next suggestion; text stays in memory.
func (b *Bot) OnMessage(e *events.GuildMessageCreate) {
	m := e.Message
	if self := selfID(e.Client()); self != 0 && m.Author.ID == self {
		b.typing.stop(e.ChannelID)
	}
	b.maybeSettings(e)
	b.forward(e)
	b.watchBots(e)
	b.watchChimes(e)
	b.musicSkipped(e.ChannelID, m)
	if links := b.musicLinks(e.ChannelID, m); len(links) > 0 {
		if b.inBeta(e.ChannelID) {
			go b.replyMusic(e.ChannelID, m, links)
		} else {
			go b.replyMusicV1(e.ChannelID, m, links)
		}
	}
	if b.buf == nil || m.Content == "" || !b.modeIn(rules.Suggestions, e.ChannelID).On() {
		return
	}
	b.buf.Add(e.ChannelID, toMessage(m))
}

// OnMessageUpdate follows an edited message the cleanroom is answering or has
// answered: its job restarts on the new text, or the earlier reply is changed.
func (b *Bot) OnMessageUpdate(e *events.GuildMessageUpdate) {
	if b.cleanroom == nil {
		return
	}
	b.cleanroom.edit(e.ChannelID, e.MessageID, e.Message.Content)
}

// EnableHook forwards each mention of the bot, or reply to it, in channels and
// only there, through send. Without channels it stays off.
func (b *Bot) EnableHook(send hook.Sender, channels ...snowflake.ID) {
	if len(channels) == 0 {
		b.hook = nil
		return
	}
	b.UseHook(send)
	b.hookOnly = channels
}

// UseHook wires the mention hook up and leaves where it acts to the rules
// (SetRules).
func (b *Bot) UseHook(send hook.Sender) {
	b.hook, b.limiter, b.botWatch, b.chimes = send, hook.NewLimiter(), hook.NewBotWatch(), hook.NewChimeWatch()
}

// KeepTypingStop lets another program end the typing shown for an alarm by
// creating a file named after the channel in dir.
func (b *Bot) KeepTypingStop(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b.typing.dir = dir
	return nil
}

// KeepBotAlarms persists the bot-conversation alarm times in path.
func (b *Bot) KeepBotAlarms(path string) error {
	if b.botWatch == nil {
		return nil
	}
	return b.botWatch.Keep(path, b.clock.Now())
}

// hookEvent classifies m, posted in channel, for the hook: nothing while the
// hook is off or outside its channels, or when m does not address self.
func (b *Bot) hookEvent(channel snowflake.ID, m discord.Message, self snowflake.ID) (hook.Event, bool) {
	if b.hook == nil || !b.modeIn(rules.Hook, channel).On() {
		return hook.Event{}, false
	}
	hm := hook.Message{Channel: channel, ID: m.ID, Author: m.Author.ID, AuthorIsBot: m.Author.Bot}
	for _, u := range m.Mentions {
		hm.Mentioned = append(hm.Mentioned, u.ID)
	}
	if r := m.ReferencedMessage; r != nil {
		hm.ReplyToAuthor = r.Author.ID
	}
	return hook.Classify(hm, self, nil) // channel checked above, threads included
}

// forward tells the manager, ids only, that the bot was addressed. It never replies.
func (b *Bot) forward(e *events.GuildMessageCreate) {
	ev, ok := b.hookEvent(e.ChannelID, e.Message, selfID(e.Client()))
	if !ok {
		return
	}
	if !b.limiter.Allow(ev.Author, b.clock.Now()) {
		slog.Info("hook: rate limited", "channel", ev.Channel.String(), "author", ev.Author.String())
		return
	}
	go b.typing.start(ev.Channel)
	b.dispatch(ev, CleanroomJob{Trigger: hook.MentionAlarm, Channel: ev.Channel, Message: ev.Message, Author: ev.Author,
		Addressed: true, Content: e.Message.Content, Intent: "reply to a " + string(ev.Kind) + " of Tally"})
}

func toMessage(m discord.Message) suggest.Message {
	return suggest.Message{Author: m.Author.ID, Name: m.Author.EffectiveName(), Text: m.Content, Verified: !m.Author.Bot}
}

// prefill asks for a suggestion within SuggestBudget and returns nil on any
// failure, so the caller opens the plain modal.
func (b *Bot) prefill(channel snowflake.ID) *command.Prefill {
	if b.sg == nil || !b.modeIn(rules.Suggestions, channel).On() {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), SuggestBudget)
	defer cancel()
	msgs := b.buf.Recent(channel)
	if len(msgs) == 0 { // after a restart: one history fetch, then the buffer takes over
		hist, err := b.api.GetMessages(channel, 0, 0, 0, b.fetch, rest.WithCtx(ctx))
		if err != nil {
			slog.Warn("suggest: fetch history", logging.KeyErr, err)
			return nil
		}
		for _, m := range slices.Backward(hist) {
			if m.Content != "" {
				msgs = append(msgs, toMessage(m))
			}
		}
		b.buf.Seed(channel, msgs)
	}
	r, err := b.sg.Suggest(ctx, msgs)
	if err != nil {
		slog.Warn("suggest", logging.KeyErr, err)
		return nil
	}
	return &command.Prefill{Name: r.Name, Desc: r.Desc, Duration: r.Duration, Users: r.Users}
}

// OnCommand answers /ping create with the create modal, prefilled when
// suggestions are on and the model answers in time.
func (b *Bot) OnCommand(e *events.ApplicationCommandInteractionCreate) {
	if e.Data.Type() == discord.ApplicationCommandTypePrimaryEntryPoint {
		b.onLaunch(e)
		return
	}
	if !b.gate(e.Channel().ID(), e.CreateMessage) {
		return
	}
	d := e.SlashCommandInteractionData()
	if !b.cmd.Matches(d) {
		return
	}
	if err := e.Modal(command.Modal(b.prefill(e.Channel().ID()))); err != nil {
		slog.Warn("open create modal", logging.KeyErr, err)
	}
}

// OnModal handles the create and ping modals.
func (b *Bot) OnModal(e *events.ModalSubmitInteractionCreate) {
	if isMusicID(e.Data.CustomID) { // music has its own channel list
		b.onMusicModal(e)
		return
	}
	if !b.gate(e.Channel().ID(), e.CreateMessage) {
		return
	}
	if e.Data.CustomID == command.ModalID {
		b.create(e)
		return
	}
	a, role, err := button.Parse(e.Data.CustomID)
	if err != nil || a != button.PingSubmit {
		return
	}
	b.mu.Lock()
	g, ok := b.st.Group(role)
	b.mu.Unlock()
	var msg discord.MessageCreate
	switch {
	case !ok:
		msg = ephemeral(ended)
	case !CanPing(g, e.User().ID, memberPerms(e.Member())):
		msg = ephemeral(membersOnly)
	default:
		msg = button.PingMessage(e.Data, role, e.User().ID)
	}
	if err := e.CreateMessage(msg); err != nil {
		slog.Warn("ping", logging.KeyRole, role, logging.KeyErr, err)
	}
}

func (b *Bot) create(e *events.ModalSubmitInteractionCreate) {
	g, err := command.Parse(e.Data, b.clock.Now())
	if err != nil {
		_ = e.CreateMessage(b.retry(e.User().ID, e.Data, err))
		return
	}
	guild := e.GuildID()
	if guild == nil {
		return
	}
	g.Guild, g.Channel, g.Creator = *guild, e.Channel().ID(), e.User().ID
	if err := e.DeferCreateMessage(true); err != nil {
		slog.Warn("defer create", logging.KeyErr, err)
		return
	}
	answer := "Created **" + g.Name + "**."
	if users := command.Interested(e.Data); len(users) > 0 {
		answer += " Maybe invite:"
		for _, u := range users {
			answer += " " + discord.UserMention(u)
		}
	}
	if err := b.start(&g); err != nil {
		slog.Warn("create group", logging.KeyGuild, g.Guild, logging.KeyErr, err)
		answer = createFailure(err)
	}
	if _, err := e.Client().Rest.UpdateInteractionResponse(e.ApplicationID(), e.Token(),
		discord.MessageUpdate{Content: &answer, AllowedMentions: &discord.AllowedMentions{}}); err != nil {
		slog.Warn("answer create", logging.KeyErr, err)
	}
}

// start makes the role, records it at once, posts the card and arms the timers.
func (b *Bot) start(g *group.Group) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	roles, err := b.api.GetRoles(g.Guild)
	if err != nil {
		return err
	}
	if len(roles) >= RoleHeadroom {
		return errRoleCap
	}
	none := discord.Permissions(0)
	r, err := b.api.CreateRole(g.Guild, discord.RoleCreate{Name: group.RoleName(g.Name), Permissions: &none, Mentionable: false})
	if err != nil {
		return err
	}
	g.Role = r.ID
	if err := b.st.AddRole(g.Guild, g.Role, g.EndsAt); err != nil {
		// Unrecorded, nothing would ever delete it.
		_ = b.api.DeleteRole(g.Guild, g.Role)
		return err
	}
	m, err := b.api.CreateMessage(g.Channel, card.Create(*g))
	if err != nil {
		_ = b.api.DeleteRole(g.Guild, g.Role)
		_ = b.st.Forget(g.Role)
		return err
	}
	g.Message = m.ID
	if err := b.st.PutGroup(*g); err != nil {
		return err
	}
	b.Arm(*g)
	slog.Info("group created", logging.KeyGuild, g.Guild, logging.KeyRole, g.Role)
	return nil
}

// OnComponent handles the card's buttons and remind select.
func (b *Bot) OnComponent(e *events.ComponentInteractionCreate) {
	if isSettingsID(e.Data.CustomID()) { // settings work where every module is off
		b.onSettings(e)
		return
	}
	if isMusicID(e.Data.CustomID()) { // music has its own channel list
		b.onMusicComponent(e)
		return
	}
	if !b.gate(e.Channel().ID(), e.CreateMessage) {
		return
	}
	if e.Data.CustomID() == fixID {
		b.fix(e)
		return
	}
	a, role, err := button.Parse(e.Data.CustomID())
	if err != nil {
		return
	}
	if a == button.Ping {
		b.mu.Lock()
		g, ok := b.st.Group(role)
		b.mu.Unlock()
		switch {
		case ok && !CanPing(g, e.User().ID, memberPerms(e.Member())):
			err = e.CreateMessage(ephemeral(membersOnly))
		case ok:
			err = e.Modal(button.PingModal(g))
		default:
			err = e.CreateMessage(ephemeral(ended))
		}
		if err != nil {
			slog.Warn("open ping modal", logging.KeyErr, err)
		}
		return
	}
	if a == button.Add {
		b.openPicker(e, role)
		return
	}
	if a == button.AddPick {
		b.onPick(e, role)
		return
	}
	if a == button.End {
		b.end(e, role)
		return
	}
	user := e.User().ID
	var answer string
	switch a {
	case button.Join:
		answer = b.member(e, role, user, true)
	case button.Leave:
		answer = b.member(e, role, user, false)
	case button.Remind:
		answer = b.setReminder(e, role, user)
	}
	if answer != "" {
		if err := e.CreateMessage(ephemeral(answer)); err != nil {
			slog.Warn("answer component", logging.KeyErr, err)
		}
	}
}

var ended = notice("Group has ended", "")

// member joins or leaves and answers with the updated card, or with text.
func (b *Bot) member(e *events.ComponentInteractionCreate, role, user snowflake.ID, join bool) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	g, ok := b.st.Group(role)
	if !ok {
		return ended
	}
	change, apply := g.Leave, b.api.RemoveMemberRole
	if join {
		change, apply = g.Join, b.api.AddMemberRole
	}
	if err := change(user); err != nil {
		return fail(err)
	}
	if err := apply(g.Guild, user, role); err != nil {
		slog.Warn("toggle role", logging.KeyRole, role, logging.KeyUser, user, logging.KeyErr, err)
		return notice("Discord refused the role change", "")
	}
	if err := b.st.PutGroup(g); err != nil {
		return fail(err)
	}
	if err := e.UpdateMessage(card.Update(g, false)); err != nil {
		slog.Warn("update card", logging.KeyRole, role, logging.KeyErr, err)
	}
	return ""
}

func (b *Bot) setReminder(e *events.ComponentInteractionCreate, role, user snowflake.ID) string {
	values := e.StringSelectMenuInteractionData().Values
	if len(values) == 0 {
		return notice("Pick a reminder", "")
	}
	lead, err := button.Lead(values[0])
	if err != nil {
		return fail(err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	g, ok := b.st.Group(role)
	if !ok {
		return ended
	}
	g.Remind(user, lead)
	if err := b.st.PutGroup(g); err != nil {
		return fail(err)
	}
	b.sched.Cancel(remindKey(role, user))
	if lead == 0 {
		return "Reminder cleared."
	}
	b.armReminder(g, group.Reminder{User: user, Lead: lead})
	return fmt.Sprintf("You will get a DM %s before the end.", short(lead))
}

// membersOnly is the answer to a ping from someone outside the group.
var membersOnly = notice("Members only", "Join the group to ping it.")

// CanPing is a current member of the group or anyone with Manage Messages.
// The role is not mentionable, so this is the only way to ping it.
func CanPing(g group.Group, user snowflake.ID, perms discord.Permissions) bool {
	return slices.Contains(g.Members, user) || perms.Has(discord.PermissionManageMessages)
}

func memberPerms(m *discord.ResolvedMember) discord.Permissions {
	if m == nil {
		return 0
	}
	return m.Permissions
}

// CanEnd is the creator or anyone with Manage Messages.
func CanEnd(g group.Group, user snowflake.ID, perms discord.Permissions) bool {
	return user == g.Creator || perms.Has(discord.PermissionManageMessages)
}

func (b *Bot) end(e *events.ComponentInteractionCreate, role snowflake.ID) {
	b.mu.Lock()
	g, ok := b.st.Group(role)
	b.mu.Unlock()
	var perms discord.Permissions
	if m := e.Member(); m != nil {
		perms = m.Permissions
	}
	switch {
	case !ok:
		_ = e.CreateMessage(ephemeral(ended))
	case !CanEnd(g, e.User().ID, perms):
		_ = e.CreateMessage(ephemeral(notice("Not allowed", "Only the creator or a moderator can end this.")))
	default:
		if err := e.DeferUpdateMessage(); err != nil {
			slog.Warn("defer end", logging.KeyErr, err)
		}
		b.Expire(role)
	}
}
