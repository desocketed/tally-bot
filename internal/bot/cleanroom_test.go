package bot

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/disgoorg/snowflake/v2"

	"tally-bot/internal/hook"
)

// gatedRunner blocks each run until its message id is released.
type gatedRunner struct {
	mu      sync.Mutex
	started []snowflake.ID
	gates   map[snowflake.ID]chan CleanroomResult
	startCh chan snowflake.ID
}

func newGatedRunner() *gatedRunner {
	return &gatedRunner{gates: map[snowflake.ID]chan CleanroomResult{}, startCh: make(chan snowflake.ID, 16)}
}

func (g *gatedRunner) gate(id snowflake.ID) chan CleanroomResult {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.gates[id] == nil {
		g.gates[id] = make(chan CleanroomResult, 1)
	}
	return g.gates[id]
}

func (g *gatedRunner) run(ctx context.Context, j CleanroomJob) CleanroomResult {
	g.mu.Lock()
	g.started = append(g.started, j.Message)
	g.mu.Unlock()
	g.startCh <- j.Message
	select {
	case r := <-g.gate(j.Message):
		return r
	case <-ctx.Done():
		return CleanroomResult{Outcome: OutcomeTimeout}
	}
}

func (g *gatedRunner) waitStart(t *testing.T) snowflake.ID {
	t.Helper()
	select {
	case id := <-g.startCh:
		return id
	case <-time.After(2 * time.Second):
		t.Fatal("no run started")
		return 0
	}
}

func (g *gatedRunner) noStart(t *testing.T) {
	t.Helper()
	select {
	case id := <-g.startCh:
		t.Fatalf("run %d started too early", id)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestCleanroomSlotsAndChannels(t *testing.T) {
	g := newGatedRunner()
	done := make(chan CleanroomJob, 16)
	c := newCleanroom(g.run, func(j CleanroomJob, _ CleanroomResult, _ time.Duration) { done <- j })
	c.debounce = 0

	c.submit(CleanroomJob{Channel: 1, Message: 11})
	if g.waitStart(t) != 11 {
		t.Fatal("first job")
	}
	// Channel 1 is busy: another author's 12 waits, then their 13 replaces it.
	c.submit(CleanroomJob{Channel: 1, Message: 12, Author: 9})
	c.submit(CleanroomJob{Channel: 1, Message: 13, Author: 9})
	g.noStart(t)
	c.submit(CleanroomJob{Channel: 2, Message: 21})
	if g.waitStart(t) != 21 {
		t.Fatal("second channel runs alongside")
	}
	// Both slots taken.
	c.submit(CleanroomJob{Channel: 3, Message: 31})
	g.noStart(t)

	g.gate(11) <- CleanroomResult{Outcome: OutcomeSkip}
	<-done
	if id := g.waitStart(t); id != 13 {
		t.Fatalf("after channel 1 frees: started %d, want the latest 13", id)
	}
	g.gate(21) <- CleanroomResult{Outcome: OutcomeSilent}
	<-done
	if id := g.waitStart(t); id != 31 {
		t.Fatalf("started %d, want 31", id)
	}
	g.gate(13) <- CleanroomResult{}
	g.gate(31) <- CleanroomResult{}
	<-done
	<-done
	for _, id := range g.started {
		if id == 12 {
			t.Error("the replaced job ran")
		}
	}
}

func TestCleanroomDebounceCoalescesBurst(t *testing.T) {
	g := newGatedRunner()
	done := make(chan CleanroomJob, 4)
	c := newCleanroom(g.run, func(j CleanroomJob, _ CleanroomResult, _ time.Duration) { done <- j })
	c.debounce = 200 * time.Millisecond

	// One author's burst: each message restarts the wait; only the newest runs.
	c.submit(CleanroomJob{Channel: 1, Author: 7, Message: 1})
	time.Sleep(100 * time.Millisecond)
	c.submit(CleanroomJob{Channel: 1, Author: 7, Message: 2})
	time.Sleep(100 * time.Millisecond)
	g.noStart(t) // 1 would be due by now; 2's wait restarted at 100 ms
	c.submit(CleanroomJob{Channel: 1, Author: 7, Message: 3})
	if id := g.waitStart(t); id != 3 {
		t.Fatalf("started %d, want the newest 3", id)
	}
	g.gate(3) <- CleanroomResult{Outcome: OutcomePosted}
	<-done
	g.noStart(t)
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.started) != 1 {
		t.Errorf("runs %v, want one", g.started)
	}
}

func TestCleanroomSupersedesRun(t *testing.T) {
	g := newGatedRunner()
	done := make(chan CleanroomResult, 4)
	c := newCleanroom(g.run, func(_ CleanroomJob, r CleanroomResult, _ time.Duration) { done <- r })
	c.debounce = 0

	c.submit(CleanroomJob{Channel: 1, Author: 7, Message: 1})
	g.waitStart(t)
	// Someone else writing does not stop it.
	c.submit(CleanroomJob{Channel: 1, Author: 8, Message: 2})
	g.noStart(t)
	// The same author writing again stops the stale run; theirs goes first.
	c.submit(CleanroomJob{Channel: 1, Author: 7, Message: 3})
	if r := <-done; r.Outcome != OutcomeSuperseded {
		t.Errorf("stale run: %q", r.Outcome)
	}
	if id := g.waitStart(t); id != 2 {
		t.Fatalf("started %d, want the waiting 2 first", id)
	}
	g.gate(2) <- CleanroomResult{}
	<-done
	if id := g.waitStart(t); id != 3 {
		t.Fatalf("started %d, want 3", id)
	}
	g.gate(3) <- CleanroomResult{}
	<-done
}

func TestCleanroomTimeout(t *testing.T) {
	g := newGatedRunner()
	got := make(chan CleanroomResult, 1)
	c := newCleanroom(g.run, func(_ CleanroomJob, r CleanroomResult, _ time.Duration) { got <- r })
	c.debounce = 0
	c.timeout = 20 * time.Millisecond
	c.submit(CleanroomJob{Channel: 1, Message: 1})
	if r := <-got; r.Outcome != OutcomeTimeout {
		t.Errorf("outcome %q", r.Outcome)
	}
}

func TestCleanroomReplacesAlarms(t *testing.T) {
	b := newBot(t, &fakeAPI{})
	var mu sync.Mutex
	var alarms []hook.Alarm
	sent := make(chan struct{}, 4)
	b.UseHook(func(a hook.Alarm) error {
		mu.Lock()
		alarms = append(alarms, a)
		mu.Unlock()
		sent <- struct{}{}
		return nil
	})
	b.UseCleanroom(func(context.Context, CleanroomJob) CleanroomResult {
		return CleanroomResult{Outcome: OutcomePosted, Reply: 77}
	})
	b.cleanroom.debounce = 0
	b.typing.start(5)
	ev := hook.Event{Kind: hook.Mention, Channel: 5, Message: 6, Author: 7}
	b.dispatch(ev, CleanroomJob{Trigger: hook.MentionAlarm, Channel: 5, Message: 6, Author: 7})
	select {
	case <-sent:
	case <-time.After(2 * time.Second):
		t.Fatal("no FYI alarm")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(alarms) != 1 {
		t.Fatalf("alarms %v", alarms)
	}
	r, ok := alarms[0].(hook.Replied)
	if !ok || r.Outcome != OutcomePosted || r.Reply != 77 || r.Message != 6 || r.Trigger != hook.MentionAlarm {
		t.Errorf("alarm %#v", alarms[0])
	}
	b.typing.mu.Lock()
	defer b.typing.mu.Unlock()
	if b.typing.runs[5] != nil {
		t.Error("typing still on after the run")
	}
}

func TestCleanroomOffRaisesAlarm(t *testing.T) {
	b := newBot(t, &fakeAPI{})
	sent := make(chan hook.Alarm, 1)
	b.UseHook(func(a hook.Alarm) error { sent <- a; return nil })
	ev := hook.Event{Kind: hook.Mention, Channel: 5, Message: 6, Author: 7}
	b.dispatch(ev, CleanroomJob{})
	if a := <-sent; a.Name() != hook.MentionAlarm {
		t.Errorf("alarm %s", a.Name())
	}
}

func TestCleanroomResult(t *testing.T) {
	for _, c := range []struct {
		timedOut bool
		code     int
		out      string
		want     CleanroomResult
	}{
		{false, 0, "LEAK: clean\n1234567890\n", CleanroomResult{Outcome: OutcomePosted, Reply: 1234567890}},
		{false, 0, "reacted 👍\n", CleanroomResult{Outcome: OutcomeReacted}},
		{false, 2, "SILENT: x", CleanroomResult{Outcome: OutcomeSilent}},
		{false, 3, "", CleanroomResult{Outcome: OutcomeApproval}},
		{false, 4, "SKIP: x", CleanroomResult{Outcome: OutcomeSkip}},
		{false, 1, "", CleanroomResult{Outcome: OutcomeError}},
		{true, -1, "", CleanroomResult{Outcome: OutcomeTimeout}},
	} {
		if got := cleanroomResult(c.timedOut, c.code, c.out); got != c.want {
			t.Errorf("%d %q: got %+v", c.code, c.out, got)
		}
	}
}

func TestExecCleanroom(t *testing.T) {
	dir := t.TempDir()
	script := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	args := filepath.Join(dir, "args")
	post := script("post", `printf '%s\n' "$@" > `+args+`; echo "RUN: r1" >&2; echo 555`)
	j := CleanroomJob{Channel: 1, Message: 2, Author: 3, Addressed: true, Intent: "say hi"}
	if r := ExecCleanroom(post)(context.Background(), j); r != (CleanroomResult{Outcome: OutcomePosted, Reply: 555}) {
		t.Errorf("post: %+v", r)
	}
	b, _ := os.ReadFile(args)
	if want := "--addressed\n--author\n3\n1\n2\nsay hi\n"; string(b) != want {
		t.Errorf("args %q", b)
	}
	crash := script("crash", "exit 1")
	if r := ExecCleanroom(crash)(context.Background(), j); r.Outcome != OutcomeError {
		t.Errorf("crash: %+v", r)
	}
	hang := script("hang", "sleep 30 & sleep 30")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	if r := ExecCleanroom(hang)(ctx, j); r.Outcome != OutcomeTimeout {
		t.Errorf("hang: %+v", r)
	}
	if time.Since(start) > 3*time.Second {
		t.Error("the hung run's group was not killed")
	}
	if r := ExecCleanroom(filepath.Join(dir, "missing"))(context.Background(), j); r.Outcome != OutcomeError {
		t.Errorf("missing: %+v", r)
	}
}
