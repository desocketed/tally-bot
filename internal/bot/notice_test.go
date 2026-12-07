package bot

import (
	"testing"
	"time"

	"ping-groups/internal/group"
)

func TestFailFormat(t *testing.T) {
	want := "**Duration out of range**\nUse 15m to 72h, e.g. 90m."
	if got := fail(group.ErrDuration); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := short(90 * time.Minute); got != "1h30m" {
		t.Error(got)
	}
	if got := notice("Group is full", ""); got != "**Group is full**" {
		t.Error(got)
	}
}
