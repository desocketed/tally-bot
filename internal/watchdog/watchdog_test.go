package watchdog

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"
)

type fakeClock struct{ now time.Time }

func (c *fakeClock) Now() time.Time { return c.now }
func (c *fakeClock) After(time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	ch <- c.now
	return ch
}

type fakeGateway struct {
	calls   []string
	openErr []error // one per Open call, nil when exhausted
}

func (g *fakeGateway) Open(context.Context) error {
	g.calls = append(g.calls, "open")
	if len(g.openErr) == 0 {
		return nil
	}
	err := g.openErr[0]
	g.openErr = g.openErr[1:]
	return err
}
func (g *fakeGateway) Close(context.Context) { g.calls = append(g.calls, "close") }
func (g *fakeGateway) CloseWithCode(_ context.Context, code int, _ string) {
	if code != closeResumable {
		panic("watchdog must keep the session on its first close")
	}
	g.calls = append(g.calls, "close-resumable")
}

func setup(errs ...error) (*Watchdog, *fakeClock, *fakeGateway) {
	clock := &fakeClock{now: time.Date(2026, 12, 8, 10, 56, 0, 0, time.UTC)}
	gw := &fakeGateway{openErr: errs}
	return New(clock, slog.New(slog.NewTextHandler(io.Discard, nil))), clock, gw
}

func TestActiveGatewayIsLeftAlone(t *testing.T) {
	w, clock, gw := setup()
	for range 10 {
		clock.now = clock.now.Add(time.Minute)
		w.Touch()
		if !w.Check(context.Background(), gw) {
			t.Fatal("check failed on an active gateway")
		}
	}
	if len(gw.calls) != 0 {
		t.Fatalf("calls = %v, want none", gw.calls)
	}
}

func TestQuietGatewayResumes(t *testing.T) {
	w, clock, gw := setup()
	clock.now = clock.now.Add(DefaultStale - time.Second)
	w.Check(context.Background(), gw)
	if len(gw.calls) != 0 {
		t.Fatalf("reopened before stale: %v", gw.calls)
	}
	clock.now = clock.now.Add(time.Second)
	if !w.Check(context.Background(), gw) {
		t.Fatal("check failed")
	}
	if want := []string{"close-resumable", "open"}; !slices.Equal(gw.calls, want) {
		t.Fatalf("calls = %v, want %v", gw.calls, want)
	}
	if !w.Healthy() {
		t.Fatal("not healthy after reopen")
	}
}

func TestFailedResumeFallsBackToIdentify(t *testing.T) {
	w, clock, gw := setup(errors.New("gateway is already connected"))
	clock.now = clock.now.Add(time.Hour)
	if !w.Check(context.Background(), gw) {
		t.Fatal("check failed")
	}
	if want := []string{"close-resumable", "open", "close", "open"}; !slices.Equal(gw.calls, want) {
		t.Fatalf("calls = %v, want %v", gw.calls, want)
	}
}

func TestFailedIdentifyRetriesNextCheck(t *testing.T) {
	boom := errors.New("dial timeout")
	w, clock, gw := setup(boom, boom)
	clock.now = clock.now.Add(time.Hour)
	if w.Check(context.Background(), gw) {
		t.Fatal("check reported up after both opens failed")
	}
	if w.Healthy() {
		t.Fatal("healthy after a failed reopen")
	}
	gw.calls = nil
	if !w.Check(context.Background(), gw) {
		t.Fatal("retry failed")
	}
	if want := []string{"close-resumable", "open"}; !slices.Equal(gw.calls, want) {
		t.Fatalf("retry calls = %v, want %v", gw.calls, want)
	}
}

func TestRunStopsWithContext(t *testing.T) {
	w, _, gw := setup()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	w.Run(ctx, gw) // returns rather than looping forever
}
