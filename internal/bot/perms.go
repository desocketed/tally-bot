package bot

import (
	"log/slog"
	"strings"

	"tally-bot/internal/logging"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"
)

// Perms answers permission questions from the gateway cache, never over REST.
type Perms interface {
	// BotCanPost reports whether the bot can see and write in channel. A
	// channel the cache does not know yet counts as writable: the cache fills
	// at startup, and the rules still decide.
	BotCanPost(channel snowflake.ID) bool
	// Member is what member may do in channel (a thread counts as its parent).
	Member(channel snowflake.ID, m discord.Member) (discord.Permissions, bool)
}

// SetPerms makes a channel where the bot lacks View Channel or Send Messages
// (Send Messages in Threads, in a thread) a hard off: every module is off
// there whatever the rules say.
func (b *Bot) SetPerms(p Perms) { b.perms = p }

// canPost is the bot's own right to speak: it must see the channel and be
// allowed to send, in a thread through the thread permission.
func canPost(p discord.Permissions, thread bool) bool {
	send := discord.PermissionSendMessages
	if thread {
		send = discord.PermissionSendMessagesInThreads
	}
	return p.Has(discord.PermissionViewChannel) && p.Has(send)
}

// PermCache is the part of the gateway cache the permission checks read.
type PermCache interface {
	ChannelCache
	SelfMember(guild snowflake.ID) (discord.Member, bool)
	MemberPermissionsInChannel(channel discord.GuildChannel, member discord.Member) discord.Permissions
}

// CachePerms reads permissions from the gateway cache.
func CachePerms(c PermCache) Perms { return cachePerms{c} }

type cachePerms struct{ c PermCache }

// where is the channel whose overwrites apply to channel, and whether channel
// is a thread.
func (p cachePerms) where(channel snowflake.ID) (discord.GuildChannel, bool, bool) {
	thread := false
	if t, ok := p.c.GuildThread(channel); ok && t.ParentID() != nil {
		channel, thread = *t.ParentID(), true
	}
	gc, ok := p.c.Channel(channel)
	return gc, thread, ok
}

func (p cachePerms) BotCanPost(channel snowflake.ID) bool {
	gc, thread, ok := p.where(channel)
	if !ok {
		return true
	}
	self, ok := p.c.SelfMember(gc.GuildID())
	if !ok {
		return true
	}
	return canPost(p.c.MemberPermissionsInChannel(gc, self), thread)
}

func (p cachePerms) Member(channel snowflake.ID, m discord.Member) (discord.Permissions, bool) {
	gc, _, ok := p.where(channel)
	if !ok {
		return 0, false
	}
	return p.c.MemberPermissionsInChannel(gc, m), true
}

// needed are the guild permissions the bot works with, named as shown in the
// warning.
var needed = []struct {
	name string
	perm discord.Permissions
}{
	{"Manage Roles", discord.PermissionManageRoles},
	{"View Channels", discord.PermissionViewChannel},
	{"Send Messages", discord.PermissionSendMessages},
	{"Add Reactions", discord.PermissionAddReactions},
	{"Read Message History", discord.PermissionReadMessageHistory},
}

// Missing names what the bot lacks of needed in p.
func Missing(p discord.Permissions) []string {
	if p.Has(discord.PermissionAdministrator) {
		return nil
	}
	var out []string
	for _, n := range needed {
		if !p.Has(n.perm) {
			out = append(out, n.name)
		}
	}
	return out
}

// GuildPermCache is the cache part CheckGuild reads.
type GuildPermCache interface {
	SelfMember(guild snowflake.ID) (discord.Member, bool)
	MemberPermissions(member discord.Member) discord.Permissions
}

// CheckGuild logs one warning listing the permissions the bot lacks in guild.
func CheckGuild(c GuildPermCache, guild snowflake.ID) {
	self, ok := c.SelfMember(guild)
	if !ok {
		return
	}
	if m := Missing(c.MemberPermissions(self)); len(m) > 0 {
		slog.Warn("missing guild permissions", logging.KeyGuild, guild, "missing", strings.Join(m, ", "))
	}
}
