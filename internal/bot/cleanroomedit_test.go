package bot

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/disgoorg/snowflake/v2"
)

// recorder answers each run with the next queued result and records the jobs.
type recorder struct {
	mu   sync.Mutex
	jobs []CleanroomJob
	res  []CleanroomResult
	ran  chan struct{}
}

func newRecorder(res ...CleanroomResult) *recorder {
	return &recorder{res: res, ran: make(chan struct{}, 8)}
}

func (r *recorder) run(_ context.Context, j CleanroomJob) CleanroomResult {
	r.mu.Lock()
	r.jobs = append(r.jobs, j)
	var out CleanroomResult
	if len(r.res) > 0 {
		out, r.res = r.res[0], r.res[1:]
	}
	r.mu.Unlock()
	r.ran <- struct{}{}
	return out
}

func (r *recorder) wait(t *testing.T) {
	t.Helper()
	select {
	case <-r.ran:
	case <-time.After(2 * time.Second):
		t.Fatal("no run")
	}
	time.Sleep(20 * time.Millisecond) // the done bookkeeping
}

func (r *recorder) none(t *testing.T) {
	t.Helper()
	select {
	case <-r.ran:
		t.Fatal("unexpected run")
	case <-time.After(60 * time.Millisecond):
	}
}

func newEditCleanroom(r *recorder) *cleanroom {
	c := newCleanroom(r.run, func(CleanroomJob, CleanroomResult, time.Duration) {})
	c.debounce = 0
	return c
}

func TestEditAfterReplyEditsTheReply(t *testing.T) {
	r := newRecorder(CleanroomResult{Outcome: OutcomePosted, Reply: 90})
	c := newEditCleanroom(r)
	c.submit(CleanroomJob{Channel: 1, Author: 7, Message: 10, Content: "hi"})
	r.wait(t)
	c.edit(1, 10, "hi there")
	r.wait(t)
	if got := r.jobs[1]; got.EditOf != 90 || got.Message != 10 {
		t.Errorf("rerun %+v, want EditOf 90 on message 10", got)
	}
}

func TestEditIgnored(t *testing.T) {
	r := newRecorder(CleanroomResult{Outcome: OutcomePosted, Reply: 90})
	c := newEditCleanroom(r)
	c.submit(CleanroomJob{Channel: 1, Author: 7, Message: 10, Content: "hi"})
	r.wait(t)
	c.edit(1, 10, "hi") // embed or preview update: same text
	c.edit(1, 99, "x")  // not a message the cleanroom answered
	c.edit(2, 10, "x")  // another channel
	r.none(t)
	c.now = func() time.Time { return time.Now().Add(EditWindow + time.Minute) }
	c.edit(1, 10, "much later")
	r.none(t)
}

func TestEditOfFinishedSilentRunIgnored(t *testing.T) {
	r := newRecorder(CleanroomResult{Outcome: OutcomeSilent})
	c := newEditCleanroom(r)
	c.submit(CleanroomJob{Channel: 1, Author: 7, Message: 10, Content: "hi"})
	r.wait(t)
	c.edit(1, 10, "hello")
	r.none(t)
}

func TestEditRestartsPendingJob(t *testing.T) {
	r := newRecorder()
	c := newEditCleanroom(r)
	c.debounce = 300 * time.Millisecond
	c.submit(CleanroomJob{Channel: 1, Author: 7, Message: 9, Content: "a"})
	c.submit(CleanroomJob{Channel: 1, Author: 7, Message: 10, Content: "b"})
	time.Sleep(150 * time.Millisecond)
	c.edit(1, 9, "a2") // an earlier part of the burst: the wait starts over
	time.Sleep(150 * time.Millisecond)
	r.none(t)
	r.wait(t)
	if len(r.jobs) != 1 || r.jobs[0].Message != 10 || r.jobs[0].EditOf != 0 {
		t.Errorf("jobs %+v", r.jobs)
	}
}

func TestEditSupersedesRunningJob(t *testing.T) {
	g := newGatedRunner()
	done := make(chan CleanroomResult, 4)
	c := newCleanroom(g.run, func(_ CleanroomJob, res CleanroomResult, _ time.Duration) { done <- res })
	c.debounce = 0
	c.submit(CleanroomJob{Channel: 1, Author: 7, Message: 10, Content: "a"})
	g.waitStart(t)
	c.edit(1, 10, "b")
	if res := <-done; res.Outcome != OutcomeSuperseded {
		t.Errorf("outcome %q", res.Outcome)
	}
	if id := g.waitStart(t); id != 10 {
		t.Errorf("restarted %d", id)
	}
	g.gate(10) <- CleanroomResult{}
	<-done
}

func TestEditWhileReplyIsBeingPosted(t *testing.T) {
	// the run posted just as the edit arrived: the rerun still edits that reply
	release := make(chan struct{})
	r := newRecorder(CleanroomResult{Outcome: OutcomePosted, Reply: snowflake.ID(55)})
	run := func(ctx context.Context, j CleanroomJob) CleanroomResult {
		if j.Message == 10 && j.EditOf == 0 && len(r.jobs) == 0 {
			res := r.run(ctx, j)
			<-release // outlives the stop, as a post already under way does
			return res
		}
		return r.run(ctx, j)
	}
	c := newCleanroom(run, func(CleanroomJob, CleanroomResult, time.Duration) {})
	c.debounce = 0
	c.submit(CleanroomJob{Channel: 1, Author: 7, Message: 10, Content: "a"})
	r.wait(t)
	c.edit(1, 10, "b")
	close(release)
	r.wait(t)
	if len(r.jobs) != 2 || r.jobs[1].EditOf != 55 {
		t.Errorf("jobs %+v, want a rerun with EditOf 55", r.jobs)
	}
}

func TestEditLine(t *testing.T) {
	id, text, ok := editLine("EDIT: 123\nnew text\nmore\n")
	if !ok || id != 123 || text != "new text\nmore" {
		t.Errorf("got %v %q %v", id, text, ok)
	}
	if _, _, ok := editLine("EDIT: 123\n"); ok {
		t.Error("empty text accepted")
	}
	r := cleanroomResult(false, 0, "EDIT: 5\nhey")
	if r.Outcome != OutcomeEdited || r.Reply != 5 || r.Text != "hey" {
		t.Errorf("%+v", r)
	}
}
