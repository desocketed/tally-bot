package config

import (
	"log/slog"
	"os"
	"strings"
)

// Getenv reads a TALLY_BOT_* variable and falls back to the PING_GROUPS_*
// name it replaced, logging a warning when the old name is what it found.
// Delete this file and use os.Getenv once no deployment sets the old names.
func Getenv(name string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	old := "PING_GROUPS_" + strings.TrimPrefix(name, "TALLY_BOT_")
	v := os.Getenv(old)
	if v != "" {
		slog.Warn("deprecated environment variable, rename it", "old", old, "new", name)
	}
	return v
}
