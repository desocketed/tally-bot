package bot

import (
	"errors"
	"testing"
	"time"

	"github.com/disgoorg/snowflake/v2"

	"tally-bot/internal/scheduler"
)

// ticker is a clock moved by hand; due timers fire in advance.
type ticker struct {
	now    time.Time
	timers []*tick
}

type tick struct {
	at      time.Time
	f       func()
	stopped bool
}

func (t *tick) Stop() bool { t.stopped = true; return true }

func (c *ticker) Now() time.Time { return c.now }
func (c *ticker) AfterFunc(d time.Duration, f func()) scheduler.Timer {
	t := &tick{at: c.now.Add(d), f: f}
	c.timers = append(c.timers, t)
	return t
}

func (c *ticker) advance(d time.Duration) {
	c.now = c.now.Add(d)
	for _, t := range c.timers {
		if !t.stopped && !t.at.After(c.now) {
			t.stopped = true
			t.f()
		}
	}
}

func newTestTyper(err error) (*typer, *ticker, *[]snowflake.ID) {
	clk := &ticker{now: time.Unix(1000, 0)}
	var got []snowflake.ID
	return newTyper(func(c snowflake.ID) error { got = append(got, c); return err }, clk), clk, &got
}

func TestTypingStartsAtOnceAndRenews(t *testing.T) {
	ty, clk, got := newTestTyper(nil)
	ty.start(7)
	if len(*got) != 1 {
		t.Fatalf("typing at once: %v", *got)
	}
	clk.advance(TypingEvery)
	clk.advance(TypingEvery)
	if len(*got) != 3 {
		t.Errorf("renewed every %v: %v", TypingEvery, *got)
	}
}

func TestTypingStopsOnPost(t *testing.T) {
	ty, clk, got := newTestTyper(nil)
	ty.start(7)
	ty.stop(7)
	clk.advance(TypingEvery)
	if len(*got) != 1 {
		t.Errorf("typing after the post: %v", *got)
	}
	ty.stop(8) // never started: harmless
}

func TestTypingStopsAtLimit(t *testing.T) {
	ty, clk, got := newTestTyper(nil)
	ty.start(7)
	for range 20 {
		clk.advance(TypingEvery)
	}
	if want := int(TypingLimit/TypingEvery) + 1; len(*got) != want {
		t.Errorf("sent %d, want %d", len(*got), want)
	}
	if len(ty.runs) != 0 {
		t.Error("run kept past the limit")
	}
}

func TestTypingRestartExtendsWithoutDoubling(t *testing.T) {
	ty, clk, got := newTestTyper(nil)
	ty.start(7)
	clk.advance(TypingEvery)
	ty.start(7)
	n := len(*got)
	clk.advance(TypingEvery)
	if len(*got) != n+1 {
		t.Errorf("one renewal expected after restart: %d then %d", n, len(*got))
	}
}

func TestTypingErrorKeepsGoing(t *testing.T) {
	ty, clk, got := newTestTyper(errors.New("rest down"))
	ty.start(7)
	clk.advance(TypingEvery)
	if len(*got) != 2 {
		t.Errorf("a failed call must not end typing: %v", *got)
	}
}
