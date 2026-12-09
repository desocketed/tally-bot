package rules

import (
	"bytes"
	"context"
	"os"
	"time"
)

// Watch polls the rules file every interval and calls apply with the new rules
// when its content changed and parses. A file that does not parse is reported
// to bad and the previous rules stay in force. Polling the content survives
// editors that replace the file by rename. It returns when ctx ends.
func Watch(ctx context.Context, path string, interval time.Duration, apply func(*Rules), bad func(error)) {
	last, _ := os.ReadFile(path)
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue // briefly missing mid-rename; the next poll will see it
		}
		if bytes.Equal(data, last) {
			continue
		}
		last = data
		r, err := Parse(data)
		if err != nil {
			bad(err)
			continue
		}
		apply(r)
	}
}
