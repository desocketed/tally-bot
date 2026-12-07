// Package hook forwards "someone addressed the bot" events to the manager
// session. An event carries ids and a kind only, never message text, so
// nothing a stranger typed can reach the manager as an instruction.
package hook

import (
	"fmt"
	"os/exec"
	"slices"
	"sync"
	"time"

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
	PerAuthor = 60 * time.Second
	// PerHour caps the events over any sliding hour.
	PerHour = 20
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

// Alarm is the alarm name the manager session sees.
const Alarm = "discord-mention"

// Text renders the event as the alarm message: ids only.
func (e Event) Text() string {
	return fmt.Sprintf("%s: kind=%s channel=%s message=%s author=%s; fetch the text only through the cleanroom",
		Alarm, e.Kind, e.Channel, e.Message, e.Author)
}

// Sender delivers an event to the manager.
type Sender func(Event) error

// Bus sends through homun-msg, the container's bus to a session's inbox.
func Bus(to string) Sender {
	return func(e Event) error {
		out, err := exec.Command("homun-msg", "send", to, Alarm, e.Text()).CombinedOutput()
		if err != nil {
			return fmt.Errorf("homun-msg send %s: %w: %s", to, err, out)
		}
		return nil
	}
}
