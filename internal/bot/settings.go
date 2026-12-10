package bot

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/snowflake/v2"

	"tally-bot/internal/logging"
	"tally-bot/internal/rules"
)

// The settings panel: a member who may manage the channel or the server
// mentions the bot with the word "settings"; the bot answers with an "Open
// settings" button, and the button opens the panel as an ephemeral message so
// only that member sees it. The panel holds a scope select and one select per
// module. Nothing is trusted from the panel: each interaction re-checks the
// member's permissions as Discord resolved them for that interaction, and
// derives the target ids from the channel the interaction came from.

const (
	settingsPrefix = "st:"
	settingsOpen   = "st:open"
	settingsScope  = "st:scope"
	settingsMod    = "st:m:" // st:m:<scope>:<module>
	inherit        = "inherit"
	settingsWord   = "settings"
)

// settingsScopeName is what a panel edits.
type settingsScopeName string

const (
	scopeServer  settingsScopeName = "server"
	scopeChannel settingsScopeName = "channel"
	scopeThread  settingsScopeName = "thread"
)

func isSettingsID(id string) bool { return strings.HasPrefix(id, settingsPrefix) }

// SetRulesFile turns the settings panel on: edits are written to path.
func (b *Bot) SetRulesFile(path string) { b.rulesPath = path }

// settingsAsk reports whether content addresses self with just "settings".
func settingsAsk(content string, self snowflake.ID) bool {
	token, nick := fmt.Sprintf("<@%d>", self), fmt.Sprintf("<@!%d>", self)
	if !strings.Contains(content, token) && !strings.Contains(content, nick) {
		return false
	}
	rest := strings.NewReplacer(token, "", nick, "").Replace(content)
	return strings.EqualFold(strings.TrimSpace(rest), settingsWord)
}

// canEdit is whether perms allow editing scope: the server needs Manage
// Server, a channel or thread needs Manage Channels (or Manage Server).
func canEdit(scope settingsScopeName, perms discord.Permissions) bool {
	if perms.Has(discord.PermissionAdministrator) || perms.Has(discord.PermissionManageGuild) {
		return true
	}
	return scope != scopeServer && perms.Has(discord.PermissionManageChannels)
}

// target is the rules table and id a scope edits from place p; false when p
// has no such scope (a thread scope outside a thread).
func target(scope settingsScopeName, p rules.Place) (rules.Kind, snowflake.ID, bool) {
	switch scope {
	case scopeServer:
		return rules.Server, p.Guild, p.Guild != 0
	case scopeThread:
		return rules.Channel, p.Channel, p.Parent != 0
	case scopeChannel:
		if p.Parent != 0 {
			return rules.Channel, p.Parent, true
		}
		return rules.Channel, p.Channel, p.Channel != 0
	}
	return 0, 0, false
}

// scopesAt lists the scopes a panel opened at p offers, most specific first.
func scopesAt(p rules.Place) []settingsScopeName {
	if p.Channel == 0 { // a server picked from a DM
		return []settingsScopeName{scopeServer}
	}
	if p.Parent != 0 {
		return []settingsScopeName{scopeThread, scopeChannel, scopeServer}
	}
	return []settingsScopeName{scopeChannel, scopeServer}
}

func (s settingsScopeName) label(p rules.Place) string {
	switch s {
	case scopeServer:
		return "Whole server"
	case scopeThread:
		return "This thread"
	case scopeChannel:
		if p.Parent != 0 {
			return "The channel of this thread"
		}
		return "This channel"
	}
	return string(s)
}

// placeOf is the place a scope's effective modes are read at.
func placeOf(scope settingsScopeName, p rules.Place) rules.Place {
	switch scope {
	case scopeServer:
		return rules.Place{Guild: p.Guild}
	case scopeChannel:
		if p.Parent != 0 {
			return rules.Place{Guild: p.Guild, Channel: p.Parent}
		}
	}
	return p
}

// modeChoices are the values a module's select offers, in order.
func modeChoices(mod rules.Module) []string {
	if mod.HasBeta() {
		return []string{"stable", "beta", "off"}
	}
	return []string{"on", "off"}
}

func titleCase(s string) string { return strings.ToUpper(s[:1]) + s[1:] }

// moduleSelect is the select for mod in scope: the scope's own rule is the
// default option, or Inherit when it has none (a server has nothing to
// inherit, so no rule shows as Off there).
func moduleSelect(r *rules.Rules, p rules.Place, scope settingsScopeName, mod rules.Module, at string) discord.StringSelectMenuComponent {
	kind, id, _ := target(scope, p)
	own, set := r.Own(kind, id, mod)
	cur := ""
	if set {
		cur = own.Name(mod)
	}
	var opts []discord.StringSelectMenuOption
	for _, v := range modeChoices(mod) {
		opts = append(opts, discord.NewStringSelectMenuOption(titleCase(v), v).
			WithDefault(set && cur == v || !set && scope == scopeServer && v == "off"))
	}
	if scope != scopeServer {
		eff := r.Mode(mod, placeOf(scope, p))
		o := discord.NewStringSelectMenuOption("Inherit", inherit).
			WithDescription("Follow the wider scope (now " + eff.Name(mod) + ")").WithDefault(!set)
		opts = append(opts, o)
	}
	return discord.NewStringSelectMenu(settingsMod+string(scope)+":"+string(mod)+at, string(mod), opts...)
}

// panelFor is the content and components of the settings panel for scope at p.
// at is the id suffix of a panel opened from a DM (see atSuffix), else "".
func panelFor(r *rules.Rules, p rules.Place, scope settingsScopeName, at string) (string, []discord.LayoutComponent) {
	var scopes []discord.StringSelectMenuOption
	for _, s := range scopesAt(p) {
		scopes = append(scopes, discord.NewStringSelectMenuOption(s.label(p), string(s)).WithDefault(s == scope))
	}
	rows := []discord.LayoutComponent{discord.NewActionRow(discord.NewStringSelectMenu(settingsScope+at, "Where", scopes...))}
	var lines []string
	where := placeOf(scope, p)
	for _, mod := range rules.Panel {
		rows = append(rows, discord.NewActionRow(moduleSelect(r, p, scope, mod, at)))
	}
	for _, mod := range rules.Modules {
		lines = append(lines, fmt.Sprintf("`%s` %s", mod, r.Mode(mod, where).Name(mod)))
	}
	return "**Settings: " + strings.ToLower(scope.label(p)) + "**\nIn force here: " + strings.Join(lines, ", ") +
		"\nInherit follows the wider scope. A channel where the bot cannot post stays off.", rows
}

var (
	errSettingsOff = errors.New("settings are not enabled")
	errNoScope     = errors.New("no such scope here")
)

// change applies value (a mode word or "inherit") for mod in scope at p on
// behalf of a member with perms. A refusal for the member comes back as text;
// an error is a failure to log.
func (b *Bot) change(perms discord.Permissions, p rules.Place, scope settingsScopeName, mod rules.Module, value string) (refusal string, err error) {
	if b.rulesPath == "" {
		return "", errSettingsOff
	}
	if !canEdit(scope, perms) {
		if scope == scopeServer {
			return "Changing the whole server needs the Manage Server permission.", nil
		}
		return "Changing a channel needs the Manage Channels permission.", nil
	}
	kind, id, ok := target(scope, p)
	if !ok {
		return "", errNoScope
	}
	if !slices.Contains(rules.Panel, mod) {
		return "", fmt.Errorf("unknown module %q", mod)
	}
	var mode rules.Mode
	set := value != inherit
	if set {
		if mode, err = rules.ParseMode(mod, value); err != nil {
			return "", err
		}
	}
	b.editMu.Lock()
	defer b.editMu.Unlock()
	cur, err := rules.Load(b.rulesPath) // an unreadable hand edit is never overwritten
	if err != nil {
		return "", err
	}
	next := cur.With(kind, id, mod, mode, set)
	if err := next.Save(b.rulesPath); err != nil {
		return "", err
	}
	b.ReplaceRules(next)
	return "", nil
}

// maybeSettings answers "@bot settings" from a member who may change settings
// with a button that opens the panel privately. Anyone else gets silence.
func (b *Bot) maybeSettings(e *events.GuildMessageCreate) {
	m := e.Message
	if b.rulesPath == "" || b.perms == nil || m.Author.Bot || m.Member == nil ||
		!settingsAsk(m.Content, selfID(e.Client())) {
		return
	}
	member := *m.Member
	member.User = m.Author
	perms, ok := b.perms.Member(e.ChannelID, member)
	if !ok || !canEdit(scopeChannel, perms) || !b.perms.BotCanPost(e.ChannelID) {
		return
	}
	reply := discord.MessageCreate{
		Content:          "Settings are for members who can manage this channel or server.",
		AllowedMentions:  &discord.AllowedMentions{},
		MessageReference: &discord.MessageReference{MessageID: &m.ID},
		Components: []discord.LayoutComponent{discord.NewActionRow(
			discord.NewPrimaryButton("Open settings", settingsOpen))},
	}
	if _, err := b.api.CreateMessage(e.ChannelID, reply); err != nil {
		slog.Warn("settings: post the button", logging.KeyErr, err)
	}
}

// onSettings handles the settings button and selects.
func (b *Bot) onSettings(e *events.ComponentInteractionCreate) {
	var perms discord.Permissions
	if m := e.Member(); m != nil {
		perms = m.Permissions
	}
	say := func(text string) {
		if err := e.CreateMessage(ephemeral(text)); err != nil {
			slog.Warn("settings: answer", logging.KeyErr, err)
		}
	}
	if b.rulesPath == "" || b.locate == nil {
		say("Settings are not available.")
		return
	}
	id, guild, channel, remote := splitAt(e.Data.CustomID())
	if !remote && b.launchChoice(e, id) {
		return
	}
	var p rules.Place
	if remote { // opened from the DM: the place is in the id, the member is checked afresh
		var ok bool
		if p, perms, ok = b.remotePlace(e.User().ID, guild, channel); !ok {
			say("You cannot change settings there any more.")
			return
		}
	} else {
		var ok bool
		if p, ok = b.locate(e.Channel().ID()); !ok {
			say("I cannot tell where this is, so I cannot change settings here.")
			return
		}
	}
	at := ""
	if remote {
		at = atSuffix(guild, channel)
	}
	scope := firstScope(p)
	var data discord.StringSelectMenuInteractionData
	if sel, ok := e.Data.(discord.StringSelectMenuInteractionData); ok {
		data = sel
	}
	switch {
	case id == settingsOpen:
		if !canEdit(scopeChannel, perms) {
			say("Settings are for members who can manage this channel or server.")
			return
		}
	case id == settingsScope && len(data.Values) == 1:
		scope = settingsScopeName(data.Values[0])
		if _, _, ok := target(scope, p); !ok || !canEdit(scope, perms) {
			say("You cannot change that scope.")
			return
		}
	case strings.HasPrefix(id, settingsMod) && len(data.Values) == 1:
		s, mod, _ := strings.Cut(strings.TrimPrefix(id, settingsMod), ":")
		scope = settingsScopeName(s)
		refusal, err := b.change(perms, p, scope, rules.Module(mod), data.Values[0])
		switch {
		case refusal != "":
			say(refusal)
			return
		case err != nil:
			slog.Warn("settings: change", logging.KeyUser, e.User().ID, logging.KeyErr, err)
			say("Could not save that change. Try again later.")
			return
		}
		slog.Info("settings changed", logging.KeyUser, e.User().ID, "scope", s, "module", mod, "value", data.Values[0])
	default:
		return
	}
	content, rows := panelFor(b.rules.Load(), p, scope, at)
	var err error
	if id == settingsOpen {
		err = e.CreateMessage(discord.MessageCreate{Content: content, Components: rows, Flags: discord.MessageFlagEphemeral})
	} else {
		err = e.UpdateMessage(discord.MessageUpdate{Content: &content, Components: &rows})
	}
	if err != nil {
		slog.Warn("settings: show the panel", logging.KeyErr, err)
	}
}

// launchPanel is the answer to the Launch button: the settings panel for the
// channel the button was pressed in, shown only to the member who pressed it.
// perms are the member's, as Discord resolved them for the interaction.
func (b *Bot) launchPanel(perms discord.Permissions, channel snowflake.ID) discord.MessageCreate {
	if b.rulesPath == "" || b.locate == nil {
		return ephemeral("Settings are not available.")
	}
	if !canEdit(scopeChannel, perms) {
		return ephemeral("Settings are for members who can manage this channel or server.")
	}
	p, ok := b.locate(channel)
	if !ok {
		return ephemeral("I cannot tell where this is, so I cannot change settings here.")
	}
	content, rows := panelFor(b.rules.Load(), p, firstScope(p), "")
	return discord.MessageCreate{Content: content, Components: rows, Flags: discord.MessageFlagEphemeral}
}

// onLaunch answers the primary entry point command with the settings panel.
func (b *Bot) onLaunch(e *events.ApplicationCommandInteractionCreate) {
	if e.GuildID() == nil { // the bot's DM: pick a server first
		if err := e.CreateMessage(b.serverPicker(e.User().ID)); err != nil {
			slog.Warn("launch: show the servers", logging.KeyErr, err)
		}
		return
	}
	var perms discord.Permissions
	if m := e.Member(); m != nil {
		perms = m.Permissions
	}
	if err := e.CreateMessage(b.launchPanel(perms, e.Channel().ID())); err != nil {
		slog.Warn("launch: show the panel", logging.KeyErr, err)
	}
}
