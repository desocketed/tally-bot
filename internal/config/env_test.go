package config

import "testing"

func TestGetenvFallsBackToOldName(t *testing.T) {
	t.Setenv("PING_GROUPS_X", "old")
	if got := Getenv("TALLY_BOT_X"); got != "old" {
		t.Errorf("fallback = %q, want old", got)
	}
	t.Setenv("TALLY_BOT_X", "new")
	if got := Getenv("TALLY_BOT_X"); got != "new" {
		t.Errorf("new name = %q, want new", got)
	}
}
