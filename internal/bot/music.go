package bot

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"tally-bot/internal/hook"
	"tally-bot/internal/logging"
	"tally-bot/internal/music"
	"tally-bot/internal/rules"
)

// Resolver looks a music link's track up on every keyless service.
type Resolver interface {
	Resolve(ctx context.Context, link string) (music.Result, error)
}

// Music is what the music feature needs.
type Music struct {
	Resolver Resolver
	// Keyed holds the client of each service that needs a key, see
	// music.NewKeyedClients; a service without one is never searched.
	Keyed map[music.Service]music.KeyedClient
	Prefs *music.Prefs
	Keys  *music.Keys
	// Requests holds the "Other service…" requests; nil turns them off.
	Requests *music.Requests
	// NotMusic lists link hosts judged not music: they raise no alarm. May be nil.
	NotMusic *music.NotMusic
	// Beta lists the channels (or threads) that get the v2 reply and where
	// the v2 interactions work. They count as music channels too.
	Beta []snowflake.ID
}

// MusicBudget bounds the lookups for one message or interaction, queueing
// included.
const MusicBudget = 2 * time.Minute

// musicSeenFor is how long a handled message id is remembered, so a replayed
// gateway event never gets a second reply.
const musicSeenFor = time.Hour

type musicLinks struct {
	Music
	only    []snowflake.ID // channels music acts in, beta ones included (lists only, not rules)
	beta    []snowflake.ID // channels that get the v2 reply
	mu      sync.Mutex
	seen    map[snowflake.ID]time.Time
	alarmed map[snowflake.ID]time.Time // messages already reported as ignored
}

// EnableMusic answers music links in channels and m.Beta, and only there.
// Channels outside m.Beta get the track's official YouTube link alone (v1);
// beta channels get it with a row of links to the other services (v2).
// Without any channel it stays off.
func (b *Bot) EnableMusic(m Music, channels ...snowflake.ID) {
	only := slices.Concat(channels, m.Beta)
	if len(only) == 0 {
		b.music = nil
		return
	}
	b.UseMusic(m)
	b.music.only = only
}

// UseMusic wires music up and leaves where it acts to the rules (SetRules).
func (b *Bot) UseMusic(m Music) {
	b.music = &musicLinks{Music: m, beta: m.Beta, seen: map[snowflake.ID]time.Time{}, alarmed: map[snowflake.ID]time.Time{}}
}

// inBeta reports whether channel gets the v2 reply and interactions.
func (b *Bot) inBeta(channel snowflake.ID) bool {
	return b.music != nil && b.modeIn(rules.Music, channel) == rules.Beta
}

// first reports whether message is new, and remembers it.
func (m *musicLinks) first(message snowflake.ID, now time.Time) bool {
	return m.once(m.seen, message, now)
}

// once reports whether message is new to seen, and remembers it there.
func (m *musicLinks) once(seen map[snowflake.ID]time.Time, message snowflake.ID, now time.Time) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, at := range seen {
		if now.Sub(at) > musicSeenFor {
			delete(seen, id)
		}
	}
	if _, ok := seen[message]; ok {
		return false
	}
	seen[message] = now
	return true
}

// musicSkipped reports the first link of m, posted in a channel music acts
// in, that the bot passes over unread.
func (b *Bot) musicSkipped(channel snowflake.ID, m discord.Message) {
	if b.music == nil || !b.modeIn(rules.Music, channel).On() {
		return
	}
	if s, ok := music.FirstSkipped(m.Content, b.inBeta(channel), b.music.NotMusic.Has); ok {
		b.reportIgnored(channel, m, s)
	}
}

// reportIgnored logs, and tells the manager through the hook, that a link of
// m got no reply; at most once per message, never for a bot's message.
func (b *Bot) reportIgnored(channel snowflake.ID, m discord.Message, s music.Skipped) {
	if m.Author.Bot || !b.music.once(b.music.alarmed, m.ID, b.clock.Now()) {
		return
	}
	a := hook.MusicIgnored{Channel: channel, Message: m.ID, Host: s.Host, Shape: s.Shape, Reason: string(s.Reason)}
	slog.Info("music: link ignored", "channel", channel.String(), "message", m.ID.String(),
		"host", s.Host, "shape", s.Shape, "reason", string(s.Reason))
	send := b.hook
	if send == nil {
		return
	}
	go func() {
		if err := send(a); err != nil {
			slog.Warn("hook: ignored link not delivered", logging.KeyErr, err)
		}
	}()
}

// musicLinks returns the links of m to answer, or none: music off, an
// music channel list that lacks the channel, a bot author, a repeat. YouTube
// links count in beta channels only.
func (b *Bot) musicLinks(channel snowflake.ID, m discord.Message) []string {
	if b.music == nil || !b.modeIn(rules.Music, channel).On() || m.Author.Bot {
		return nil
	}
	find := music.Find
	if b.inBeta(channel) {
		find = music.FindWithYouTube
	}
	links := find(m.Content)
	if len(links) == 0 || !b.music.first(m.ID, b.clock.Now()) {
		return nil
	}
	return links
}

// replyMusicV1 looks each link up and replies to m with the official YouTube
// links found, one per line, letting Discord embed them. Nothing found,
// nothing posted.
func (b *Bot) replyMusicV1(channel snowflake.ID, m discord.Message, links []string) {
	ctx, cancel := context.WithTimeout(context.Background(), MusicBudget)
	defer cancel()
	var found []string
	for _, l := range links {
		r, err := b.music.Resolver.Resolve(ctx, l)
		if err != nil {
			slog.Warn("music: lookup", logging.KeyErr, err)
			continue
		}
		if !r.Found {
			b.reportIgnored(channel, m, music.Skip(l, music.NoMatch))
			continue
		}
		if !slices.Contains(found, r.YouTube.URL) {
			found = append(found, r.YouTube.URL)
		}
	}
	if len(found) == 0 {
		return
	}
	reply := discord.MessageCreate{
		Content:         strings.Join(found, "\n"),
		AllowedMentions: &discord.AllowedMentions{Parse: []discord.AllowedMentionType{}},
		Flags:           discord.MessageFlagSuppressNotifications,
	}
	if _, err := b.api.CreateMessage(channel, reply); err != nil {
		slog.Warn("music: reply", logging.KeyErr, err)
	}
}

// replyMusic looks each link up and replies to m once per track with an
// official YouTube video: the video's link, which Discord plays inline, and
// the row of service links. Nothing found, nothing posted.
//
// A posted YouTube video already plays inline, so its reply is the track's
// name, without a link, and the row; YouTube Music is left out of it when
// the post was a YouTube Music link. With no other service matched, nothing
// is posted, unless the post was an upload matched to a different, official
// video: then the row's YouTube Music link is the song's own.
func (b *Bot) replyMusic(channel snowflake.ID, m discord.Message, links []string) {
	ctx, cancel := context.WithTimeout(context.Background(), MusicBudget)
	defer cancel()
	var posted []string
	for _, l := range links {
		r, err := b.music.Resolver.Resolve(ctx, l)
		if err != nil {
			slog.Warn("music: lookup", logging.KeyErr, err)
			continue
		}
		if !r.Found {
			b.reportIgnored(channel, m, music.Skip(l, music.NoMatch))
			continue
		}
		if slices.Contains(posted, r.YouTube.URL) {
			continue
		}
		posted = append(posted, r.YouTube.URL)
		found, keyed := b.music.keyedLinks(ctx, r)
		content := r.YouTube.URL
		if r.From == music.YouTubeMusic {
			// An upload matched to the official song: its YouTube Music
			// link is news, unlike the posted video's own.
			own := r.Key == music.Key(r.YouTube.URL)
			if own && music.OnYouTubeMusic(l) {
				r.Links = maps.Clone(r.Links)
				delete(r.Links, music.YouTubeMusic)
			}
			if own && !matchedElsewhere(r, found) {
				b.reportIgnored(channel, m, music.Skip(l, music.NoMatch))
				continue
			}
			content = "🎵 " + r.Track.Title + " — " + r.Track.Artist
		}
		reply := discord.MessageCreate{
			Content:         content,
			Components:      musicRows(r, found, keyed),
			AllowedMentions: &discord.AllowedMentions{Parse: []discord.AllowedMentionType{}},
			Flags:           discord.MessageFlagSuppressNotifications,
		}
		if _, err := b.api.CreateMessage(channel, reply); err != nil {
			slog.Warn("music: reply", logging.KeyErr, err)
		}
	}
}

// matchedElsewhere reports whether a posted YouTube video's track has a
// link on a service other than YouTube Music.
func matchedElsewhere(r music.Result, found map[music.Service]string) bool {
	for s, l := range r.Links {
		if s != music.YouTubeMusic && l != "" {
			return true
		}
	}
	for _, l := range found {
		if l != "" {
			return true
		}
	}
	return false
}

// key is the key contributed for s.
func (m *musicLinks) key(s music.Service) (music.Contributed, bool) {
	if m.Keys == nil {
		return music.Contributed{}, false
	}
	return m.Keys.Get(s)
}

// keyedLinks searches r on each searchable service that needs a key and has
// one: the links found, and which services have a key.
func (m *musicLinks) keyedLinks(ctx context.Context, r music.Result) (found map[music.Service]string, keyed map[music.Service]bool) {
	found, keyed = map[music.Service]string{}, map[music.Service]bool{}
	for _, s := range music.Searchable() {
		if !s.NeedsKey() {
			continue
		}
		if _, keyed[s] = m.key(s); keyed[s] {
			found[s], _ = m.linkOn(ctx, r, s)
		}
	}
	return found, keyed
}

type linkState int

const (
	linkNone    linkState = iota // no confident match
	linkFound                    // the link
	linkNeedKey                  // the service needs a key nobody contributed
)

// linkOn is r's link on s, searching a service that needs a key with the
// contributed one when it has one.
func (m *musicLinks) linkOn(ctx context.Context, r music.Result, s music.Service) (string, linkState) {
	if l := r.Links[s]; l != "" {
		return l, linkFound
	}
	if !s.NeedsKey() {
		return "", linkNone
	}
	k, ok := m.key(s)
	c := m.Keyed[s]
	if !ok || c == nil {
		return "", linkNeedKey
	}
	if r.Track.Title == "" {
		return "", linkNone
	}
	l, found, err := c.Search(ctx, k.Key, r.Track)
	if err != nil {
		slog.Warn("music: keyed search", "service", s, logging.KeyErr, err)
	}
	if !found {
		return "", linkNone
	}
	return l, linkFound
}
