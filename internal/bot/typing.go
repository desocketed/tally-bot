package bot

import (
	"log/slog"
	"sync"
	"time"

	"github.com/disgoorg/snowflake/v2"

	"tally-bot/internal/logging"
	"tally-bot/internal/scheduler"
)

// Discord shows one typing indicator for about 10 s, so it is renewed a
// little sooner, and given up after TypingLimit if the bot never posts.
const (
	TypingEvery = 8 * time.Second
	TypingLimit = 60 * time.Second
)

// typer shows the bot as typing in the channels where an alarm was raised,
// until the bot posts there or TypingLimit passes. Best effort: failures
// are only logged at debug level.
type typer struct {
	mu   sync.Mutex
	send func(channel snowflake.ID) error
	clk  scheduler.Clock
	runs map[snowflake.ID]*typingRun
}

type typingRun struct {
	until time.Time
	timer scheduler.Timer
	done  bool
}

func newTyper(send func(snowflake.ID) error, clk scheduler.Clock) *typer {
	return &typer{send: send, clk: clk, runs: map[snowflake.ID]*typingRun{}}
}

// start shows typing in channel now and keeps it up; a second start restarts
// the time limit.
func (t *typer) start(channel snowflake.ID) {
	t.mu.Lock()
	if old := t.runs[channel]; old != nil {
		old.done = true
		if old.timer != nil {
			old.timer.Stop()
		}
	}
	r := &typingRun{until: t.clk.Now().Add(TypingLimit)}
	t.runs[channel] = r
	t.mu.Unlock()
	t.tick(channel, r)
}

// stop ends typing in channel, if it was on.
func (t *typer) stop(channel snowflake.ID) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if r := t.runs[channel]; r != nil {
		r.done = true
		if r.timer != nil {
			r.timer.Stop()
		}
		delete(t.runs, channel)
	}
}

func (t *typer) tick(channel snowflake.ID, r *typingRun) {
	t.mu.Lock()
	if r.done || !t.clk.Now().Before(r.until) {
		r.done = true
		if t.runs[channel] == r {
			delete(t.runs, channel)
		}
		t.mu.Unlock()
		return
	}
	t.mu.Unlock()
	if err := t.send(channel); err != nil {
		slog.Debug("typing: not shown", "channel", channel.String(), logging.KeyErr, err)
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !r.done {
		r.timer = t.clk.AfterFunc(TypingEvery, func() { t.tick(channel, r) })
	}
}
