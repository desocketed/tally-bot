package hook

import (
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/disgoorg/snowflake/v2"
)

const (
	// NameCooldown is the least gap between two name alarms for one channel.
	NameCooldown = 10 * time.Minute
	// SampleCooldown is the least gap between a channel's alarms of any
	// reason and its next sample.
	SampleCooldown = time.Hour
)

// ChimeAlarm is the alarm name of a Chime.
const ChimeAlarm = "discord-chime"

// ChimeReason says why an unaddressed message is worth a look.
type ChimeReason string

const (
	ByName ChimeReason = "name"   // the message names the bot without a ping
	Sample ChimeReason = "sample" // the hourly look at the conversation
)

// Chime says a human message that does not address the bot may be worth
// joining: ids and a reason, never message text.
type Chime struct {
	Reason                   ChimeReason
	Channel, Message, Author snowflake.ID
}

func (Chime) Name() string { return ChimeAlarm }

// Text renders the chime as the alarm message: ids only.
func (c Chime) Text() string {
	return fmt.Sprintf("%s: reason=%s channel=%s message=%s author=%s; fetch the text only through the cleanroom",
		ChimeAlarm, c.Reason, c.Channel, c.Message, c.Author)
}

// Names reports whether text holds name as a whole word, ignoring case:
// "Tally's" does, "tallying" does not.
func Names(text, name string) bool {
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' }
	lower, name := strings.ToLower(text), strings.ToLower(name)
	for i := 0; ; {
		j := strings.Index(lower[i:], name)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(name)
		before, after := ' ', ' '
		if start > 0 {
			before = lastRune(lower[:start])
		}
		if end < len(lower) {
			after = []rune(lower[end:])[0]
		}
		if !word(before) && !word(after) {
			return true
		}
		i = start + 1
	}
}

func lastRune(s string) rune {
	r := []rune(s)
	return r[len(r)-1]
}

// ChimeWatch decides which unaddressed human messages to raise: a name
// mention at most once per NameCooldown per channel, otherwise a sample at
// most once per SampleCooldown per channel, the first SampleCooldown after
// the channel is first seen. It keeps times in memory only.
type ChimeWatch struct {
	mu          sync.Mutex
	name, alarm map[snowflake.ID]time.Time // last name alarm, last alarm of any reason
}

func NewChimeWatch() *ChimeWatch {
	return &ChimeWatch{name: map[snowflake.ID]time.Time{}, alarm: map[snowflake.ID]time.Time{}}
}

// Human records an unaddressed human message and returns the chime to raise,
// if any. named says the message names the bot. The caller has checked that
// chime is on in channel.
func (w *ChimeWatch) Human(channel, message, author snowflake.ID, named bool, now time.Time) (Chime, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	c := Chime{Channel: channel, Message: message, Author: author}
	if _, seen := w.alarm[channel]; !seen && !named {
		w.alarm[channel] = now // a restart starts the sample clock, it does not sample
		return Chime{}, false
	}
	switch {
	case named && since(w.name, channel, now) >= NameCooldown:
		c.Reason = ByName
		w.name[channel] = now
	case since(w.alarm, channel, now) >= SampleCooldown:
		c.Reason = Sample
	default:
		return Chime{}, false
	}
	w.alarm[channel] = now
	return c, true
}

// since is how long ago m holds for channel, or forever.
func since(m map[snowflake.ID]time.Time, channel snowflake.ID, now time.Time) time.Duration {
	t, ok := m[channel]
	if !ok {
		return 1<<63 - 1
	}
	return now.Sub(t)
}
