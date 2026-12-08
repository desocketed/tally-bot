package bot

import (
	"log/slog"
	"slices"
	"sync"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/logging"
)

// ParentOf returns the parent channel of a thread; ok is false for a channel
// that is not a thread, or when it cannot be told.
type ParentOf func(channel snowflake.ID) (parent snowflake.ID, ok bool)

// SetParents lets the music and hook channel lists accept a thread whose
// parent is listed.
func (b *Bot) SetParents(p ParentOf) { b.parent = p }

// listed reports whether channel is in list, or is a thread under a channel
// in list.
func (b *Bot) listed(list []snowflake.ID, channel snowflake.ID) bool {
	if slices.Contains(list, channel) {
		return true
	}
	if b.parent == nil {
		return false
	}
	p, ok := b.parent(channel)
	return ok && slices.Contains(list, p)
}

// ThreadCache is the gateway cache's thread lookup.
type ThreadCache interface {
	GuildThread(channel snowflake.ID) (discord.GuildThread, bool)
}

// ChannelGetter fetches a channel over REST.
type ChannelGetter interface {
	GetChannel(channel snowflake.ID, opts ...rest.RequestOpt) (discord.Channel, error)
}

// Parents looks a thread's parent up in the gateway cache, then over REST,
// remembering REST answers (a thread never changes parent).
func Parents(cache ThreadCache, api ChannelGetter) ParentOf {
	var mu sync.Mutex
	known := map[snowflake.ID]snowflake.ID{} // 0: not a thread
	return func(channel snowflake.ID) (snowflake.ID, bool) {
		if t, ok := cache.GuildThread(channel); ok && t.ParentID() != nil {
			return *t.ParentID(), true
		}
		mu.Lock()
		p, seen := known[channel]
		mu.Unlock()
		if !seen {
			ch, err := api.GetChannel(channel)
			if err != nil {
				slog.Warn("look up thread parent", logging.KeyErr, err)
				return 0, false
			}
			if t, ok := ch.(discord.GuildThread); ok && t.ParentID() != nil {
				p = *t.ParentID()
			}
			mu.Lock()
			known[channel] = p
			mu.Unlock()
		}
		return p, p != 0
	}
}
