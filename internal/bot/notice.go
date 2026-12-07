package bot

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"ping-groups/internal/button"
	"ping-groups/internal/group"
)

// notice is the one form of every user-facing problem: a bold line, then at
// most one short hint line.
func notice(problem, hint string) string {
	if hint == "" {
		return "**" + problem + "**"
	}
	return "**" + problem + "**\n" + hint
}

// fail turns a domain error into a notice.
func fail(err error) string {
	switch {
	case errors.Is(err, group.ErrName):
		return notice("Invalid name", fmt.Sprintf("Use %d-%d characters, no @ # : ` or reserved words.", group.NameMin, group.NameMax))
	case errors.Is(err, group.ErrDuration):
		return notice("Duration out of range", fmt.Sprintf("Use %s to %s, e.g. 90m.", short(group.CustomMin), short(group.CustomMax)))
	case errors.Is(err, group.ErrFull):
		return notice("Group is full", "")
	case errors.Is(err, group.ErrMember):
		return notice("Already in the group", "")
	case errors.Is(err, group.ErrNotIn):
		return notice("Not in the group", "")
	case errors.Is(err, button.ErrUnknown):
		return notice("Unknown choice", "Try again.")
	}
	return notice("Something went wrong", "Try again.")
}

// short prints 15m, 1h or 72h rather than 15m0s or 1h0m0s.
func short(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}
