package bot

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/disgoorg/snowflake/v2"

	"tally-bot/internal/hook"
	"tally-bot/internal/logging"
)

// A cleanroom run gets CleanroomTimeout; at most CleanroomSlots run at once,
// and one per channel. A job waits CleanroomDebounce after its author's last
// message in the channel, so a burst of messages gets one run.
const (
	CleanroomTimeout  = 120 * time.Second
	CleanroomSlots    = 2
	CleanroomDebounce = 4 * time.Second
)

// Outcomes of a cleanroom run, as reported in the discord-replied alarm.
const (
	OutcomePosted   = "posted"
	OutcomeReacted  = "reacted"
	OutcomeSilent   = "silent"
	OutcomeSkip     = "skip"
	OutcomeApproval = "needs_approval"
	OutcomeTimeout  = "timeout"
	OutcomeError    = "error"
	// the author wrote again during the run: it was stopped for a run on the newer message
	OutcomeSuperseded = "superseded"
)

// CleanroomJob is one message the cleanroom decides on, ids only.
type CleanroomJob struct {
	Trigger                  string // hook.MentionAlarm or hook.ChimeAlarm
	Channel, Message, Author snowflake.ID
	Addressed                bool
	Intent                   string
}

// CleanroomResult is how a run ended; Reply is the posted message, if any.
type CleanroomResult struct {
	Outcome string
	Reply   snowflake.ID
}

// CleanroomRunner runs the cleanroom on j and returns once it is done or ctx ends.
type CleanroomRunner func(ctx context.Context, j CleanroomJob) CleanroomResult

// jobKey is whose job it is: one pending job per author per channel.
type jobKey struct{ channel, author snowflake.ID }

// active is a job being run.
type active struct {
	author     snowflake.ID
	cancel     context.CancelFunc
	superseded bool
}

// cleanroom runs jobs with at most slots at once and one per channel. A job
// becomes ready debounce after its author's last message in the channel; a
// newer message from the same author replaces the pending job and stops that
// author's running one, so a burst is answered once, from its newest message
// (the cleanroom gathers the rest of the burst itself).
type cleanroom struct {
	run      CleanroomRunner
	done     func(CleanroomJob, CleanroomResult, time.Duration)
	timeout  time.Duration
	debounce time.Duration
	slots    int

	mu      sync.Mutex
	running map[snowflake.ID]*active // by channel
	pending map[jobKey]CleanroomJob
	waiting map[jobKey]uint64 // keys in their debounce, by timer generation
	gen     uint64
	order   []jobKey // ready keys, oldest first
}

func newCleanroom(run CleanroomRunner, done func(CleanroomJob, CleanroomResult, time.Duration)) *cleanroom {
	return &cleanroom{run: run, done: done, timeout: CleanroomTimeout, debounce: CleanroomDebounce, slots: CleanroomSlots,
		running: map[snowflake.ID]*active{}, pending: map[jobKey]CleanroomJob{}, waiting: map[jobKey]uint64{}}
}

func (c *cleanroom) submit(j CleanroomJob) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := jobKey{j.Channel, j.Author}
	if a := c.running[j.Channel]; a != nil && a.author == j.Author && !a.superseded {
		a.superseded = true
		a.cancel()
	}
	if old, ok := c.pending[k]; ok {
		slog.Info("cleanroom: dropped for a newer message", "channel", j.Channel.String(), "message", old.Message.String())
	}
	c.pending[k] = j
	c.order = slices.DeleteFunc(c.order, func(x jobKey) bool { return x == k })
	if c.debounce <= 0 {
		c.order = append(c.order, k)
		c.pump()
		return
	}
	c.gen++
	g := c.gen
	c.waiting[k] = g
	time.AfterFunc(c.debounce, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.waiting[k] != g {
			return // a newer message restarted the wait
		}
		delete(c.waiting, k)
		c.order = append(c.order, k)
		c.pump()
	})
}

// pump starts ready jobs while slots are free; c.mu is held.
func (c *cleanroom) pump() {
	for len(c.running) < c.slots {
		i := -1
		for n, k := range c.order {
			if c.running[k.channel] == nil {
				i = n
				break
			}
		}
		if i < 0 {
			return
		}
		k := c.order[i]
		c.order = append(c.order[:i], c.order[i+1:]...)
		j := c.pending[k]
		delete(c.pending, k)
		ctx, cancel := context.WithTimeout(context.Background(), c.timeout)
		a := &active{author: j.Author, cancel: cancel}
		c.running[k.channel] = a
		go c.exec(ctx, a, j)
	}
}

func (c *cleanroom) exec(ctx context.Context, a *active, j CleanroomJob) {
	start := time.Now()
	res := c.run(ctx, j)
	a.cancel()
	c.mu.Lock()
	if a.superseded && res.Outcome != OutcomePosted && res.Outcome != OutcomeReacted {
		res = CleanroomResult{Outcome: OutcomeSuperseded}
	}
	c.mu.Unlock()
	c.done(j, res, time.Since(start))
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.running, j.Channel)
	c.pump()
}

// UseCleanroom makes the bot run the cleanroom itself on a mention or chime,
// instead of raising those alarms, and tell the manager the outcome only.
func (b *Bot) UseCleanroom(run CleanroomRunner) {
	b.cleanroom = newCleanroom(run, b.cleanroomDone)
}

// dispatch hands an alarm-worthy message to the cleanroom when it is on, else
// raises the alarm.
func (b *Bot) dispatch(a hook.Alarm, j CleanroomJob) {
	if b.cleanroom != nil {
		b.cleanroom.submit(j)
		return
	}
	go func() {
		if err := b.hook(a); err != nil {
			slog.Warn("hook: not delivered", logging.KeyErr, err)
		}
	}()
}

func (b *Bot) cleanroomDone(j CleanroomJob, r CleanroomResult, took time.Duration) {
	b.typing.stop(j.Channel)
	slog.Info("cleanroom: done", "outcome", r.Outcome, "trigger", j.Trigger, "channel", j.Channel.String(),
		"message", j.Message.String(), "reply", r.Reply.String(), "took", took.Round(time.Millisecond).String(),
		"since_message", time.Since(j.Message.Time()).Round(time.Millisecond).String())
	if b.hook == nil {
		return
	}
	a := hook.Replied{Trigger: j.Trigger, Outcome: r.Outcome, Channel: j.Channel, Message: j.Message, Reply: r.Reply, Took: took}
	if err := b.hook(a); err != nil {
		slog.Warn("hook: not delivered", logging.KeyErr, err)
	}
}

// ExecCleanroom runs the cleanroom program at path. Its exit status says the
// outcome; on a post its last output line is the new message's id. Nothing it
// prints is logged but its run id, so no message text reaches the log.
func ExecCleanroom(path string) CleanroomRunner {
	return func(ctx context.Context, j CleanroomJob) CleanroomResult {
		var args []string
		if j.Addressed {
			args = append(args, "--addressed")
		}
		args = append(args, "--author", j.Author.String(), j.Channel.String(), j.Message.String(), j.Intent)
		cmd := exec.CommandContext(ctx, path, args...)
		var out, errOut bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errOut
		// Kill the whole group: the model calls are children of nu.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
		cmd.WaitDelay = 5 * time.Second
		err := cmd.Run()
		code := 0
		var ee *exec.ExitError
		switch {
		case errors.As(err, &ee):
			code = ee.ExitCode()
		case err != nil:
			code = -1
		}
		r := cleanroomResult(ctx.Err() != nil, code, out.String())
		if r.Outcome == OutcomeError || r.Outcome == OutcomeTimeout {
			slog.Warn("cleanroom: failed", "outcome", r.Outcome, "code", code, "run", runID(errOut.String()), logging.KeyErr, err)
		}
		return r
	}
}

// cleanroomResult maps the cleanroom's exit code and output to an outcome.
func cleanroomResult(timedOut bool, code int, out string) CleanroomResult {
	if timedOut {
		return CleanroomResult{Outcome: OutcomeTimeout}
	}
	switch code {
	case 0:
		lines := strings.Fields(strings.TrimSpace(out))
		last := ""
		if len(lines) > 0 {
			last = lines[len(lines)-1]
		}
		if id, err := strconv.ParseUint(last, 10, 64); err == nil {
			return CleanroomResult{Outcome: OutcomePosted, Reply: snowflake.ID(id)}
		}
		if strings.Contains(out, "reacted") {
			return CleanroomResult{Outcome: OutcomeReacted}
		}
		return CleanroomResult{Outcome: OutcomePosted}
	case 2:
		return CleanroomResult{Outcome: OutcomeSilent}
	case 3:
		return CleanroomResult{Outcome: OutcomeApproval}
	case 4:
		return CleanroomResult{Outcome: OutcomeSkip}
	}
	return CleanroomResult{Outcome: OutcomeError}
}

// runID is the cleanroom's "RUN: <id>" from its stderr, for the log.
func runID(stderr string) string {
	for _, l := range strings.Split(stderr, "\n") {
		if id, ok := strings.CutPrefix(l, "RUN: "); ok {
			return strings.TrimSpace(id)
		}
	}
	return ""
}
