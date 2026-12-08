// Package watchdog reopens the Discord gateway when it has gone quiet.
//
// disgo v0.20.0 can leave a zombie connection behind: on a missed heartbeat ACK
// both its heartbeat and its read loop start a reconnect, the loser fails with
// "gateway is already connected", and the winner can end up on a dead socket
// that still reports Ready. Nothing in disgo notices that, so the watchdog
// does: every gateway event (heartbeat ACKs included) touches it, and when none
// has arrived for Stale it closes the gateway, tries to resume, and falls back
// to a fresh identify.
package watchdog

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

// Gateway is the part of disgo's gateway.Gateway the watchdog drives.
type Gateway interface {
	Open(ctx context.Context) error
	Close(ctx context.Context)
	CloseWithCode(ctx context.Context, code int, message string)
}

// Clock is the time source, faked in tests.
type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

// RealClock is the wall clock.
type RealClock struct{}

func (RealClock) Now() time.Time                         { return time.Now() }
func (RealClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// Defaults: Discord's heartbeat interval is about 41s, so three missed ACKs
// make a gateway stale.
const (
	DefaultStale       = 3 * time.Minute
	DefaultEvery       = 30 * time.Second
	DefaultOpenTimeout = 45 * time.Second
	closeTimeout       = 5 * time.Second
)

// closeResumable is a close code other than 1000 and 1001, so disgo keeps the
// session for a resume.
const closeResumable = 4000

// Watchdog tracks gateway activity and reopens a stale gateway.
type Watchdog struct {
	clock       Clock
	log         *slog.Logger
	stale       time.Duration
	every       time.Duration
	openTimeout time.Duration

	mu   sync.Mutex
	last time.Time
}

// New builds a Watchdog with the default timings. It counts as active from
// now, and can be touched before the gateway it will watch exists.
func New(clock Clock, log *slog.Logger) *Watchdog {
	return &Watchdog{clock: clock, log: log, stale: DefaultStale,
		every: DefaultEvery, openTimeout: DefaultOpenTimeout, last: clock.Now()}
}

// Touch records gateway activity.
func (w *Watchdog) Touch() {
	now := w.clock.Now()
	w.mu.Lock()
	w.last = now
	w.mu.Unlock()
}

// Quiet is how long ago the last gateway activity was.
func (w *Watchdog) Quiet() time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.clock.Now().Sub(w.last)
}

// Healthy reports whether the gateway was active within the stale limit.
func (w *Watchdog) Healthy() bool { return w.Quiet() < w.stale }

// Run checks gw every interval until ctx ends.
func (w *Watchdog) Run(ctx context.Context, gw Gateway) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.clock.After(w.every):
		}
		w.Check(ctx, gw)
	}
}

// Check reopens gw if it is stale. It reports whether the gateway is up
// afterwards; a failed reopen is retried on the next check.
func (w *Watchdog) Check(ctx context.Context, gw Gateway) bool {
	quiet := w.Quiet()
	if quiet < w.stale {
		return true
	}
	w.log.Warn("watchdog: gateway quiet, closing it", "quiet", quiet.Round(time.Second))
	w.closeWith(ctx, func(c context.Context) { gw.CloseWithCode(c, closeResumable, "watchdog") })
	w.log.Info("watchdog: reopening gateway (resume)")
	err := w.open(ctx, gw)
	if err == nil {
		w.log.Info("watchdog: gateway reopened")
		w.Touch()
		return true
	}
	w.log.Warn("watchdog: reopen failed, dropping the session", "err", err)
	w.closeWith(ctx, gw.Close) // 1000 clears the session, so the next open identifies
	w.log.Info("watchdog: reopening gateway (fresh identify)")
	if err := w.open(ctx, gw); err != nil {
		w.log.Error("watchdog: fresh identify failed, retrying next check", "err", err)
		return false
	}
	w.log.Info("watchdog: gateway reopened with a fresh identify")
	w.Touch()
	return true
}

func (w *Watchdog) closeWith(ctx context.Context, close func(context.Context)) {
	c, cancel := context.WithTimeout(ctx, closeTimeout)
	defer cancel()
	close(c)
}

func (w *Watchdog) open(ctx context.Context, gw Gateway) error {
	c, cancel := context.WithTimeout(ctx, w.openTimeout)
	defer cancel()
	return gw.Open(c)
}
