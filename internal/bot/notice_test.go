package bot

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/disgoorg/disgo/rest"

	"tally-bot/internal/group"
)

func TestCreateFailure(t *testing.T) {
	perm := &rest.Error{Code: rest.JSONErrorCodeLackPermissionsToPerformAction}
	access := &rest.Error{Code: rest.JSONErrorCodeMissingAccess}
	for _, err := range []error{perm, access, fmt.Errorf("wrapped: %w", perm)} {
		if got := createFailure(err); !strings.Contains(got, "Manage Roles") || strings.Contains(got, "Try again") {
			t.Errorf("%v: %q", err, got)
		}
	}
	if got := createFailure(errors.New("timeout")); !strings.Contains(got, "Try again") {
		t.Errorf("transient: %q", got)
	}
	if got := createFailure(errRoleCap); !strings.Contains(got, "250") {
		t.Errorf("cap: %q", got)
	}
}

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
