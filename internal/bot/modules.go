package bot

import (
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"tally-bot/internal/logging"
	"tally-bot/internal/rules"
)

// Module is one feature of the bot that the rules switch on and off.
type Module interface {
	// Name is the module's name in the rules file.
	Name() rules.Module
	// Wired reports whether the module has what it needs to run at all (a
	// key, a sender, storage). A module that is not wired is off whatever the
	// rules say.
	Wired() bool
}

type module struct {
	name  rules.Module
	wired func() bool
}

func (m module) Name() rules.Module { return m.name }
func (m module) Wired() bool        { return m.wired() }

// Modules returns every feature behind the module interface.
func (b *Bot) Modules() []Module {
	return []Module{
		module{rules.PingGroups, func() bool { return true }},
		module{rules.Music, func() bool { return b.music != nil }},
		module{rules.Hook, func() bool { return b.hook != nil }},
		module{rules.Suggestions, func() bool { return b.sg != nil }},
		module{rules.Chime, func() bool { return b.hook != nil }},
	}
}

// Locate finds where a channel is: its server and, for a thread, its parent.
type Locate func(channel snowflake.ID) (rules.Place, bool)

// SetRules makes the rules, rather than the Restrict and Enable lists, decide
// where each module acts. Where a channel cannot be located every module is off.
func (b *Bot) SetRules(r *rules.Rules, locate Locate) { b.rules.Store(r); b.locate = locate }

// ReplaceRules swaps in new rules while the bot runs; the locator stays. It is
// safe to call concurrently with message handling.
func (b *Bot) ReplaceRules(r *rules.Rules) { b.rules.Store(r) }

// modeIn is how module mod acts in channel.
func (b *Bot) modeIn(mod rules.Module, channel snowflake.ID) rules.Mode {
	if b.perms != nil && !b.perms.BotCanPost(channel) {
		return rules.Off // the hard off: the bot may not speak here
	}
	r := b.rules.Load()
	if r == nil {
		return b.listMode(mod, channel)
	}
	if b.locate == nil {
		return rules.Off
	}
	p, ok := b.locate(channel)
	if !ok {
		return rules.Off
	}
	return r.Mode(mod, p)
}

// listMode is the mode the channel lists give, used when there are no rules.
func (b *Bot) listMode(mod rules.Module, channel snowflake.ID) rules.Mode {
	switch mod {
	case rules.PingGroups, rules.Suggestions:
		if len(b.only) == 0 || slices.Contains(b.only, channel) {
			return rules.Stable
		}
	case rules.Music:
		switch {
		case b.music == nil || !b.listed(b.music.only, channel):
		case b.listed(b.music.beta, channel):
			return rules.Beta
		default:
			return rules.Stable
		}
	case rules.Hook:
		if b.listed(b.hookOnly, channel) {
			return rules.Stable
		}
	}
	return rules.Off
}

// Places locates channels through the gateway cache, then over REST,
// remembering REST answers (a channel never changes server or parent).
//
// A channel that cannot be located (a failed lookup, or a DM) is remembered
// for a short while too, so it costs one REST call per TTL, not one per call.
func Places(cache ChannelCache, api ChannelGetter) Locate {
	return places(cache, api, time.Now, missTTL, missMax)
}

const (
	missTTL = 5 * time.Minute
	missMax = 1024
)

func places(cache ChannelCache, api ChannelGetter, now func() time.Time, ttl time.Duration, max int) Locate {
	var mu sync.Mutex
	known := map[snowflake.ID]rules.Place{}
	missed := map[snowflake.ID]time.Time{} // when the miss expires
	miss := func(channel snowflake.ID, why string) {
		// One line per channel per TTL: the negative cache is the rate limit.
		slog.Warn("channel not located, every module stays off there", "channel", channel.String(), "why", why, "retry_in", ttl.String())
		mu.Lock()
		defer mu.Unlock()
		t := now()
		if len(missed) >= max {
			for c, exp := range missed {
				if !exp.After(t) {
					delete(missed, c)
				}
			}
		}
		if len(missed) >= max {
			clear(missed)
		}
		missed[channel] = t.Add(ttl)
	}
	return func(channel snowflake.ID) (rules.Place, bool) {
		if t, ok := cache.GuildThread(channel); ok && t.ParentID() != nil {
			return rules.Place{Guild: t.GuildID(), Channel: channel, Parent: *t.ParentID()}, true
		}
		if c, ok := cache.Channel(channel); ok {
			return rules.Place{Guild: c.GuildID(), Channel: channel}, true
		}
		mu.Lock()
		p, seen := known[channel]
		exp, missing := missed[channel]
		if missing && !exp.After(now()) {
			delete(missed, channel)
			missing = false
		}
		mu.Unlock()
		if seen {
			return p, true
		}
		if missing {
			return rules.Place{}, false
		}
		ch, err := api.GetChannel(channel)
		if err != nil {
			slog.Warn("look up channel", logging.KeyErr, err)
			miss(channel, "rest lookup failed")
			return rules.Place{}, false
		}
		gc, ok := ch.(discord.GuildChannel)
		if !ok {
			miss(channel, "not a server channel")
			return rules.Place{}, false
		}
		p = rules.Place{Guild: gc.GuildID(), Channel: channel}
		if t, ok := ch.(discord.GuildThread); ok && t.ParentID() != nil {
			p.Parent = *t.ParentID()
		}
		mu.Lock()
		known[channel] = p
		mu.Unlock()
		return p, true
	}
}

// ChannelCache is the gateway cache's channel and thread lookup.
type ChannelCache interface {
	ThreadCache
	Channel(channel snowflake.ID) (discord.GuildChannel, bool)
}
