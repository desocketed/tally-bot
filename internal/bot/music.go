package bot

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/logging"
	"ping-groups/internal/music"
)

// YouTubeFinder finds a track's official YouTube video; ok is false when
// there is none or it is not sure.
type YouTubeFinder interface {
	YouTube(ctx context.Context, link string) (v music.Video, ok bool, err error)
}

// MusicBudget bounds the lookups for one message, queueing included.
const MusicBudget = 2 * time.Minute

// musicSeenFor is how long a handled message id is remembered, so a replayed
// gateway event never gets a second reply.
const musicSeenFor = time.Hour

type musicLinks struct {
	yt   YouTubeFinder
	mu   sync.Mutex
	seen map[snowflake.ID]time.Time
}

// EnableMusic answers music links in the allowed channels with the track's
// official YouTube video. It never acts while the bot is allowed everywhere.
func (b *Bot) EnableMusic(yt YouTubeFinder) {
	b.music = &musicLinks{yt: yt, seen: map[snowflake.ID]time.Time{}}
}

// first reports whether message is new, and remembers it.
func (m *musicLinks) first(message snowflake.ID, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, at := range m.seen {
		if now.Sub(at) > musicSeenFor {
			delete(m.seen, id)
		}
	}
	if _, ok := m.seen[message]; ok {
		return false
	}
	m.seen[message] = now
	return true
}

// musicLinks returns the links of m to answer, or none: music off, an
// allow-list that is empty or lacks the channel, a bot author, a repeat.
func (b *Bot) musicLinks(channel snowflake.ID, m discord.Message) []string {
	if b.music == nil || len(b.only) == 0 || !slices.Contains(b.only, channel) || m.Author.Bot {
		return nil
	}
	links := music.Find(m.Content)
	if len(links) == 0 || !b.music.first(m.ID, b.clock.Now()) {
		return nil
	}
	return links
}

// replyMusic looks each link up and replies to m with the official YouTube
// links found, one per line, letting Discord embed them. Nothing found,
// nothing posted.
func (b *Bot) replyMusic(channel snowflake.ID, m discord.Message, links []string) {
	ctx, cancel := context.WithTimeout(context.Background(), MusicBudget)
	defer cancel()
	var found []string
	for _, l := range links {
		v, ok, err := b.music.yt.YouTube(ctx, l)
		if err != nil {
			slog.Warn("music: lookup", logging.KeyErr, err)
			continue
		}
		if ok && !slices.Contains(found, v.URL) {
			found = append(found, v.URL)
		}
	}
	if len(found) == 0 {
		return
	}
	id := m.ID
	reply := discord.MessageCreate{
		Content:          strings.Join(found, "\n"),
		MessageReference: &discord.MessageReference{MessageID: &id, ChannelID: &channel},
		AllowedMentions:  &discord.AllowedMentions{Parse: []discord.AllowedMentionType{}},
		Flags:            discord.MessageFlagSuppressNotifications,
	}
	if _, err := b.api.CreateMessage(channel, reply); err != nil {
		slog.Warn("music: reply", logging.KeyErr, err)
	}
}
