package bot

import (
	"cmp"
	"fmt"
	"iter"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/logging"
	"ping-groups/internal/rules"
)

// Launching from the bot's DM: there is no channel to edit, so the member
// picks a server where the bot is and where they may manage, then a channel,
// thread or the whole server there. The picked place rides in the custom ids
// of the panel that follows (see splitAt). Nothing in an id is trusted: every
// step asks the directory again who the member is in that server and whether
// the bot sees the channel.

const (
	settingsServers = "st:ls"  // select: a server
	settingsWhere   = "st:lw:" // st:lw:<guild>, select: the whole server or a channel
	atMark          = "@"      // panel ids end in @<guild>:<channel> when opened from a DM
	selectCap       = 25       // most options a select holds
	wholeServer     = "0"
)

// GuildInfo is a server the bot is in.
type GuildInfo struct {
	ID   snowflake.ID
	Name string
}

// ChannelInfo is a text channel or active thread the bot can see.
type ChannelInfo struct {
	ID     snowflake.ID
	Name   string
	Thread bool
}

// Directory answers the DM picker's questions about servers.
type Directory interface {
	// Guilds are the servers the bot is in.
	Guilds() []GuildInfo
	// Channels are the text channels and active threads of guild the bot can see.
	Channels(guild snowflake.ID) []ChannelInfo
	// MemberPerms are user's server-wide permissions in guild; false when
	// user is not a member or cannot be looked up.
	MemberPerms(guild, user snowflake.ID) (discord.Permissions, bool)
}

// SetDirectory turns the DM launch picker on.
func (b *Bot) SetDirectory(d Directory) { b.dir = d }

// atSuffix is the id suffix naming the place a DM panel edits.
func atSuffix(guild, channel snowflake.ID) string {
	return fmt.Sprintf("%s%d:%d", atMark, guild, channel)
}

// splitAt separates a panel id from its place suffix; remote is false for an
// id without one.
func splitAt(id string) (base string, guild, channel snowflake.ID, remote bool) {
	base, at, found := strings.Cut(id, atMark)
	if !found {
		return id, 0, 0, false
	}
	g, c, ok := strings.Cut(at, ":")
	gi, err1 := strconv.ParseUint(g, 10, 64)
	ci, err2 := strconv.ParseUint(c, 10, 64)
	if !ok || err1 != nil || err2 != nil || gi == 0 {
		return id, 0, 0, false
	}
	return base, snowflake.ID(gi), snowflake.ID(ci), true
}

// manageable are the servers where user may change settings, by name.
func (b *Bot) manageable(user snowflake.ID) []GuildInfo {
	if b.dir == nil {
		return nil
	}
	var out []GuildInfo
	for _, g := range b.dir.Guilds() {
		perms, ok := b.dir.MemberPerms(g.ID, user)
		slog.Debug("launch guild check", "guild", g.ID, "user", user, "found", ok, "perms", uint64(perms))
		if ok && canEdit(scopeChannel, perms) {
			out = append(out, g)
		}
	}
	slices.SortFunc(out, func(a, c GuildInfo) int { return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(c.Name)) })
	return out
}

// serverPicker is the first DM step: the servers user may manage.
func (b *Bot) serverPicker(user snowflake.ID) discord.MessageCreate {
	if b.rulesPath == "" || b.locate == nil || b.dir == nil {
		return ephemeral("Settings are not available.")
	}
	guilds := b.manageable(user)
	if len(guilds) == 0 {
		return ephemeral("I found no server where we both are and you can manage the server or its channels.")
	}
	var opts []discord.StringSelectMenuOption
	for _, g := range guilds[:min(len(guilds), selectCap)] {
		opts = append(opts, discord.NewStringSelectMenuOption(clip(g.Name), g.ID.String()))
	}
	return discord.MessageCreate{
		Content:    "**Settings**\nPick a server.",
		Components: []discord.LayoutComponent{discord.NewActionRow(discord.NewStringSelectMenu(settingsServers, "Server", opts...))},
		Flags:      discord.MessageFlagEphemeral,
	}
}

// clip fits a name in a select label (100 characters at most).
func clip(s string) string {
	if r := []rune(s); len(r) > 100 {
		return string(r[:99]) + "…"
	}
	return s
}

// wherePicker is the second step: the whole server or one of its channels.
// A refusal is text for the member; otherwise it is the message content and
// rows.
func (b *Bot) wherePicker(user, guild snowflake.ID) (content string, rows []discord.LayoutComponent, refusal string) {
	perms, ok := b.guildPerms(user, guild)
	if !ok {
		return "", nil, "You cannot change settings in that server, or I am not in it."
	}
	var opts []discord.StringSelectMenuOption
	if canEdit(scopeServer, perms) {
		opts = append(opts, discord.NewStringSelectMenuOption("Whole server", wholeServer))
	}
	chans := b.dir.Channels(guild)
	slices.SortStableFunc(chans, func(a, c ChannelInfo) int {
		if a.Thread != c.Thread {
			if a.Thread {
				return 1
			}
			return -1
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(c.Name))
	})
	for _, c := range chans {
		if len(opts) == selectCap {
			break
		}
		label := "#" + c.Name
		if c.Thread {
			label = c.Name + " (thread)"
		}
		opts = append(opts, discord.NewStringSelectMenuOption(clip(label), c.ID.String()))
	}
	if len(opts) == 0 {
		return "", nil, "I see no channel there that you can change."
	}
	return "**Settings**\nPick where.", []discord.LayoutComponent{discord.NewActionRow(
		discord.NewStringSelectMenu(settingsWhere+guild.String(), "Where", opts...))}, ""
}

// guildPerms are user's permissions in guild when the bot is in it and the
// user may change settings there.
func (b *Bot) guildPerms(user, guild snowflake.ID) (discord.Permissions, bool) {
	if b.dir == nil || b.rulesPath == "" || b.locate == nil {
		return 0, false
	}
	if !slices.ContainsFunc(b.dir.Guilds(), func(g GuildInfo) bool { return g.ID == guild }) {
		return 0, false
	}
	perms, ok := b.dir.MemberPerms(guild, user)
	return perms, ok && canEdit(scopeChannel, perms)
}

// remotePlace is the place a DM panel edits and what user may do there. false
// when the member, the server or the channel no longer checks out.
func (b *Bot) remotePlace(user, guild, channel snowflake.ID) (rules.Place, discord.Permissions, bool) {
	perms, ok := b.guildPerms(user, guild)
	if !ok {
		return rules.Place{}, 0, false
	}
	if channel == 0 {
		return rules.Place{Guild: guild}, perms, true
	}
	if !slices.ContainsFunc(b.dir.Channels(guild), func(c ChannelInfo) bool { return c.ID == channel }) {
		return rules.Place{}, 0, false
	}
	p, ok := b.locate(channel)
	if !ok || p.Guild != guild {
		return rules.Place{}, 0, false
	}
	return p, perms, true
}

// launchChoice handles the DM steps (server select, where select) and reports
// whether id was one of them.
func (b *Bot) launchChoice(e *events.ComponentInteractionCreate, id string) bool {
	sel, _ := e.Data.(discord.StringSelectMenuInteractionData)
	if id != settingsServers && !strings.HasPrefix(id, settingsWhere) {
		return false
	}
	say := func(text string) {
		if err := e.CreateMessage(ephemeral(text)); err != nil {
			slog.Warn("launch: answer", logging.KeyErr, err)
		}
	}
	if len(sel.Values) != 1 {
		return true
	}
	user := e.User().ID
	pick, err := strconv.ParseUint(sel.Values[0], 10, 64)
	if err != nil {
		return true
	}
	var content string
	var rows []discord.LayoutComponent
	if id == settingsServers {
		var refusal string
		if content, rows, refusal = b.wherePicker(user, snowflake.ID(pick)); refusal != "" {
			say(refusal)
			return true
		}
	} else {
		guild, err := snowflake.Parse(strings.TrimPrefix(id, settingsWhere))
		if err != nil {
			return true
		}
		channel := snowflake.ID(pick)
		if sel.Values[0] == wholeServer {
			channel = 0
		}
		p, perms, ok := b.remotePlace(user, guild, channel)
		if !ok || channel == 0 && !canEdit(scopeServer, perms) {
			say("You cannot change settings there any more.")
			return true
		}
		content, rows = panelFor(b.rules.Load(), p, firstScope(p), atSuffix(guild, channel))
	}
	if err := e.UpdateMessage(discord.MessageUpdate{Content: &content, Components: &rows}); err != nil {
		slog.Warn("launch: show the step", logging.KeyErr, err)
	}
	return true
}

// firstScope is the scope a panel opens on at p.
func firstScope(p rules.Place) settingsScopeName {
	switch {
	case p.Channel == 0:
		return scopeServer
	case p.Parent != 0:
		return scopeThread
	}
	return scopeChannel
}

// DirCache is the part of the gateway cache the directory reads.
type DirCache interface {
	Guilds() iter.Seq[discord.CacheGuild]
	ChannelsForGuild(guild snowflake.ID) iter.Seq[discord.GuildChannel]
	Channel(channel snowflake.ID) (discord.GuildChannel, bool)
	SelfMember(guild snowflake.ID) (discord.Member, bool)
	Guild(guild snowflake.ID) (discord.CacheGuild, bool)
	MemberPermissionsInChannel(channel discord.GuildChannel, member discord.Member) discord.Permissions
}

// MemberGetter is the REST side of the directory: the cache keeps only the
// bot's own member, and may lack a guild's owner or roles.
type MemberGetter interface {
	GetMember(guild, user snowflake.ID, opts ...rest.RequestOpt) (*discord.Member, error)
	GetGuild(guild snowflake.ID, withCounts bool, opts ...rest.RequestOpt) (*discord.RestGuild, error)
	GetRoles(guild snowflake.ID, opts ...rest.RequestOpt) ([]discord.Role, error)
}

// CacheDirectory answers from the gateway cache, with REST calls for the
// member, and for the owner and roles when the cache lacks them.
func CacheDirectory(c DirCache, api MemberGetter) Directory { return cacheDir{c, api} }

type cacheDir struct {
	c   DirCache
	api MemberGetter
}

func (d cacheDir) Guilds() []GuildInfo {
	var out []GuildInfo
	for g := range d.c.Guilds() {
		out = append(out, GuildInfo{ID: g.ID, Name: g.Name})
	}
	slog.Debug("directory guilds", "count", len(out))
	return out
}

// MemberPerms computes the member's server-wide permissions itself: the
// owner and administrators hold everything, otherwise the @everyone role and
// the member's roles add up. The owner id comes from the cache or REST, the
// roles from REST, so an incomplete cache cannot read as "no permissions".
func (d cacheDir) MemberPerms(guild, user snowflake.ID) (discord.Permissions, bool) {
	m, err := d.api.GetMember(guild, user)
	if err != nil || m == nil {
		slog.Debug("directory member lookup failed", "guild", guild, "user", user, "err", err)
		return 0, false
	}
	var owner snowflake.ID
	if g, ok := d.c.Guild(guild); ok {
		owner = g.OwnerID
	} else if g, err := d.api.GetGuild(guild, false); err == nil && g != nil {
		owner = g.OwnerID
	} else {
		slog.Debug("directory guild lookup failed", "guild", guild, "err", err)
	}
	if owner == user {
		slog.Debug("directory perms", "guild", guild, "user", user, "owner", true)
		return discord.PermissionsAll, true
	}
	roles, err := d.api.GetRoles(guild)
	if err != nil {
		slog.Debug("directory roles lookup failed", "guild", guild, "err", err)
		return 0, false
	}
	var perms discord.Permissions
	for _, r := range roles {
		if r.ID == guild || slices.Contains(m.RoleIDs, r.ID) {
			perms = perms.Add(r.Permissions)
		}
	}
	if perms.Has(discord.PermissionAdministrator) {
		perms = discord.PermissionsAll
	}
	slog.Debug("directory perms", "guild", guild, "user", user, "owner", false, "roles", len(m.RoleIDs), "perms", uint64(perms))
	return perms, true
}

func (d cacheDir) Channels(guild snowflake.ID) []ChannelInfo {
	self, haveSelf := d.c.SelfMember(guild)
	var out []ChannelInfo
	for ch := range d.c.ChannelsForGuild(guild) {
		info := ChannelInfo{ID: ch.ID(), Name: ch.Name()}
		look := ch
		switch t := ch.(type) {
		case discord.GuildTextChannel, discord.GuildNewsChannel:
		case discord.GuildThread:
			if t.ThreadMetadata.Archived || t.ParentID() == nil {
				continue
			}
			parent, ok := d.c.Channel(*t.ParentID())
			if !ok {
				continue
			}
			info.Thread, look = true, parent
		default:
			continue
		}
		if haveSelf && !d.c.MemberPermissionsInChannel(look, self).Has(discord.PermissionViewChannel) {
			continue
		}
		out = append(out, info)
	}
	return out
}
