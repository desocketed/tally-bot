package suggest

import (
	"sync"

	"github.com/disgoorg/snowflake/v2"
)

// Message is one chat line, already reduced to what the model gets.
type Message struct {
	Author   snowflake.ID
	Name     string
	Text     string
	Verified bool // not a bot; only these may be suggested as users
}

const maxChannels = 200

// Buffer keeps the last n messages per channel in memory only, so creating a
// group needs no history fetch. Nothing is written to disk.
type Buffer struct {
	mu    sync.Mutex
	n     int
	by    map[snowflake.ID][]Message
	order []snowflake.ID // channels, oldest first, for eviction
}

func NewBuffer(n int) *Buffer { return &Buffer{n: n, by: map[snowflake.ID][]Message{}} }

// Add appends m to channel, dropping the oldest beyond n.
func (b *Buffer) Add(channel snowflake.ID, m Message) {
	b.mu.Lock()
	defer b.mu.Unlock()
	msgs, ok := b.by[channel]
	if !ok {
		if len(b.order) >= maxChannels {
			delete(b.by, b.order[0])
			b.order = b.order[1:]
		}
		b.order = append(b.order, channel)
	}
	msgs = append(msgs, m)
	if len(msgs) > b.n {
		msgs = msgs[len(msgs)-b.n:]
	}
	b.by[channel] = msgs
}

// Seed fills an unknown channel from a one-off history fetch, oldest first.
func (b *Buffer) Seed(channel snowflake.ID, msgs []Message) {
	if len(b.Recent(channel)) > 0 {
		return
	}
	for _, m := range msgs {
		b.Add(channel, m)
	}
}

// Recent returns a copy of the channel's messages, oldest first.
func (b *Buffer) Recent(channel snowflake.ID) []Message {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Message(nil), b.by[channel]...)
}
