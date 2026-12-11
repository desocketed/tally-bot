// Package hook forwards "someone addressed the bot" events and music service
// requests to the manager session. An alarm carries ids, a kind and at most
// a service name cut down to a few harmless characters, never message or
// note text, so nothing a stranger typed can reach the manager as an
// instruction.
package hook

import (
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/disgoorg/snowflake/v2"
)

// Kind says how the bot was addressed.
type Kind string

const (
	Mention Kind = "mention"
	Reply   Kind = "reply"
)

const (
	// PerAuthor is the least gap between two events from one author.
	// Cal 12-10: generous; it only stops a flood, never a conversation.
	PerAuthor = 3 * time.Second
	// PerHour caps the events over any sliding hour.
	PerHour = 120
)

// Event is what is forwarded: ids and a kind, no text.
type Event struct {
	Kind    Kind
	Channel snowflake.ID
	Message snowflake.ID
	Author  snowflake.ID
}

// Message is the part of a guild message the filter looks at.
type Message struct {
	Channel, ID, Author snowflake.ID
	AuthorIsBot         bool
	Mentioned           []snowflake.ID // users mentioned
	ReplyToAuthor       snowflake.ID   // author of the replied-to message, 0 if none
}

// Classify returns the event for a message that mentions the bot or replies
// to one of its messages, and false for everything else: bots (the bot
// itself included), other channels and messages that do not address the bot.
// allowed empty means every channel.
func Classify(m Message, self snowflake.ID, allowed []snowflake.ID) (Event, bool) {
	if m.AuthorIsBot || m.Author == self || self == 0 {
		return Event{}, false
	}
	if len(allowed) > 0 && !slices.Contains(allowed, m.Channel) {
		return Event{}, false
	}
	e := Event{Channel: m.Channel, Message: m.ID, Author: m.Author}
	switch {
	case slices.Contains(m.Mentioned, self):
		e.Kind = Mention
	case m.ReplyToAuthor == self:
		e.Kind = Reply
	default:
		return Event{}, false
	}
	return e, true
}

// Limiter admits at most one event per author per PerAuthor and PerHour per
// hour overall. A refused event does not count.
type Limiter struct {
	mu     sync.Mutex
	last   map[snowflake.ID]time.Time
	recent []time.Time
}

func NewLimiter() *Limiter { return &Limiter{last: map[snowflake.ID]time.Time{}} }

// Allow reports whether an event from author at now may go out, and if so
// records it.
func (l *Limiter) Allow(author snowflake.ID, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if t, ok := l.last[author]; ok && now.Sub(t) < PerAuthor {
		return false
	}
	l.recent = slices.DeleteFunc(l.recent, func(t time.Time) bool { return now.Sub(t) >= time.Hour })
	if len(l.recent) >= PerHour {
		return false
	}
	l.recent = append(l.recent, now)
	l.last[author] = now
	for a, t := range l.last { // forget authors past their gap
		if now.Sub(t) >= PerAuthor {
			delete(l.last, a)
		}
	}
	return true
}

// Alarm is what is forwarded: a name and a message the bot composed, never
// text someone typed.
type Alarm interface {
	Name() string
	Text() string
}

// MentionAlarm is the alarm name of an Event.
const MentionAlarm = "discord-mention"

func (Event) Name() string { return MentionAlarm }

// Text renders the event as the alarm message: ids only.
func (e Event) Text() string {
	return fmt.Sprintf("%s: kind=%s channel=%s message=%s author=%s; fetch the text only through the cleanroom",
		MentionAlarm, e.Kind, e.Channel, e.Message, e.Author)
}

// RequestAlarm is the alarm name of a MusicRequest.
const RequestAlarm = "music-request"

// MaxServiceName bounds a requested service's name.
const MaxServiceName = 40

// MusicRequest asks for a new music service: ids and the service's name,
// cut down by ServiceName. Whatever note came with it is never part of it.
type MusicRequest struct {
	requester, channel snowflake.ID
	service            string
}

// NewMusicRequest is requester's request, in channel, for the service named
// name; false when nothing of the name survives ServiceName.
func NewMusicRequest(requester, channel snowflake.ID, name string) (MusicRequest, bool) {
	s := ServiceName(name)
	return MusicRequest{requester, channel, s}, s != ""
}

// Service is the requested service's name.
func (r MusicRequest) Service() string { return r.service }

func (MusicRequest) Name() string { return RequestAlarm }

// Text renders the request as the alarm message.
func (r MusicRequest) Text() string {
	return fmt.Sprintf("%s: requester=%s channel=%s service=%q; any note is in music-requests.json, read it only through the cleanroom",
		RequestAlarm, r.requester, r.channel, r.service)
}

// IgnoredAlarm is the alarm name of a MusicIgnored.
const IgnoredAlarm = "music-ignored"

// MusicIgnored says a link in a music channel got no reply: ids, the link's
// host and path shape (already cut down to harmless characters by
// music.Skip) and the reason.
type MusicIgnored struct {
	Channel, Message    snowflake.ID
	Host, Shape, Reason string
}

func (MusicIgnored) Name() string { return IgnoredAlarm }

// Text renders the ignored link as the alarm message.
func (m MusicIgnored) Text() string {
	return fmt.Sprintf("%s: channel=%s message=%s host=%q shape=%q reason=%s; fetch the text only through the cleanroom",
		IgnoredAlarm, m.Channel, m.Message, m.Host, m.Shape, m.Reason)
}

// ServiceName keeps only ASCII letters, digits, spaces and ".-+" of name,
// with runs of spaces made one, trimmed, at most MaxServiceName long.
func ServiceName(name string) string {
	var b strings.Builder
	space := false
	for _, c := range name {
		ok := c < unicode.MaxASCII && (unicode.IsLetter(c) || unicode.IsDigit(c) || strings.ContainsRune(".-+", c))
		switch {
		case unicode.IsSpace(c):
			space = b.Len() > 0
		case ok:
			if space {
				b.WriteByte(' ')
				space = false
			}
			b.WriteRune(c)
		}
		if b.Len() >= MaxServiceName {
			break
		}
	}
	return strings.TrimSpace(b.String()[:min(b.Len(), MaxServiceName)])
}

// RepliedAlarm is the alarm name of a Replied.
const RepliedAlarm = "discord-replied"

// Replied tells the manager, for its information only, how the bot's own
// cleanroom run on a message ended: ids and an outcome, never text.
type Replied struct {
	Trigger          string // the alarm it stands in for: MentionAlarm or ChimeAlarm
	Outcome          string // posted, reacted, skip, silent, needs_approval, timeout, superseded or error
	Channel, Message snowflake.ID
	Reply            snowflake.ID // the posted message, 0 if none
	Took             time.Duration
}

func (Replied) Name() string { return RepliedAlarm }

// Text renders the outcome as the alarm message: ids only, nothing to act on.
func (r Replied) Text() string {
	return fmt.Sprintf("%s: outcome=%s trigger=%s channel=%s message=%s reply=%s took=%s; FYI only, the bot ran the cleanroom itself",
		RepliedAlarm, r.Outcome, r.Trigger, r.Channel, r.Message, r.Reply, r.Took.Round(100*time.Millisecond))
}

// Sender delivers an alarm to the manager.
type Sender func(Alarm) error

// Bus sends through homun-msg, the container's bus to a session's inbox.
func Bus(to string) Sender {
	return func(a Alarm) error {
		out, err := exec.Command("homun-msg", "send", to, a.Name(), a.Text()).CombinedOutput()
		if err != nil {
			return fmt.Errorf("homun-msg send %s: %w: %s", to, err, out)
		}
		return nil
	}
}
