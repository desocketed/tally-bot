package bot

import (
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/disgoorg/snowflake/v2"

	"tally-bot/internal/logging"
	"tally-bot/internal/scheduler"
)

// Discord shows one typing indicator for about 10 s, so it is renewed a
// little sooner, and given up after TypingLimit if the bot never posts.
// While typing, the stop signal is checked every TypingPoll.
const (
	TypingEvery = 8 * time.Second
	TypingLimit = 60 * time.Second
	TypingPoll  = time.Second
)

// typer shows the bot as typing in the channels where an alarm was raised,
// until the bot posts there, TypingLimit passes or the stop signal comes.
// Discord has no call to stop typing: stopping only ceases the renewals, and
// the indicator fades within about 10 s. Best effort: failures are only
// logged at debug level.
type typer struct {
	mu   sync.Mutex
	send func(channel snowflake.ID) error
	clk  scheduler.Clock
	dir  string // "": no stop signal; else a file named after the channel stops it
	runs map[snowflake.ID]*typingRun
}

type typingRun struct {
	until, next time.Time
	timer       scheduler.Timer
	done        bool
}

func newTyper(send func(snowflake.ID) error, clk scheduler.Clock) *typer {
	return &typer{send: send, clk: clk, runs: map[snowflake.ID]*typingRun{}}
}

func (t *typer) signal(channel snowflake.ID) string {
	return filepath.Join(t.dir, strconv.FormatUint(uint64(channel), 10))
}

// signalled consumes the stop signal for channel.
func (t *typer) signalled(channel snowflake.ID) bool {
	return t.dir != "" && os.Remove(t.signal(channel)) == nil
}

// start shows typing in channel now and keeps it up; a second start restarts
// the time limit. A stop signal left from before is discarded.
func (t *typer) start(channel snowflake.ID) {
	t.mu.Lock()
	if old := t.runs[channel]; old != nil {
		old.done = true
		if old.timer != nil {
			old.timer.Stop()
		}
	}
	now := t.clk.Now()
	r := &typingRun{until: now.Add(TypingLimit), next: now}
	t.runs[channel] = r
	t.mu.Unlock()
	t.signalled(channel)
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
	now := t.clk.Now()
	if r.done {
		t.mu.Unlock()
		return
	}
	over := !now.Before(r.until)
	t.mu.Unlock()
	if over || t.signalled(channel) {
		t.mu.Lock()
		r.done = true
		if t.runs[channel] == r {
			delete(t.runs, channel)
		}
		t.mu.Unlock()
		return
	}
	t.mu.Lock()
	due := !now.Before(r.next)
	if due {
		r.next = now.Add(TypingEvery)
	}
	t.mu.Unlock()
	if due {
		if err := t.send(channel); err != nil {
			slog.Debug("typing: not shown", "channel", channel.String(), logging.KeyErr, err)
		}
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !r.done {
		r.timer = t.clk.AfterFunc(TypingPoll, func() { t.tick(channel, r) })
	}
}
