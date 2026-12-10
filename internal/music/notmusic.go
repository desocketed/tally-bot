package music

import (
	"bufio"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"tally-bot/internal/logging"
)

// NotMusic is the kept list of link hosts already investigated and judged
// not music: a plain text file, one host per line, `#` starts a comment, text
// after the host is a note. Matching ignores case and covers subdomains.
// The file is re-read when its modification time changes.
type NotMusic struct {
	path string

	mu    sync.Mutex
	mtime time.Time
	hosts map[string]bool
}

// OpenNotMusic is the list in path. An empty path gives a list that matches
// nothing; a file that cannot be read warns and matches nothing until it can.
func OpenNotMusic(path string) *NotMusic {
	n := &NotMusic{path: path}
	n.Has("")
	return n
}

// Has reports whether host, or a parent domain of it, is listed.
func (n *NotMusic) Has(host string) bool {
	if n == nil || n.path == "" {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.reload()
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for host != "" {
		if n.hosts[host] {
			return true
		}
		_, rest, ok := strings.Cut(host, ".")
		if !ok {
			break
		}
		host = rest
	}
	return false
}

func (n *NotMusic) reload() {
	fi, err := os.Stat(n.path)
	if err != nil {
		if n.hosts != nil || n.mtime.IsZero() {
			slog.Warn("music: not-music hosts file unreadable", "file", n.path, logging.KeyErr, err)
		}
		n.hosts, n.mtime = nil, time.Time{}
		return
	}
	if n.hosts != nil && fi.ModTime().Equal(n.mtime) {
		return
	}
	f, err := os.Open(n.path)
	if err != nil {
		slog.Warn("music: not-music hosts file unreadable", "file", n.path, logging.KeyErr, err)
		return
	}
	defer f.Close()
	hosts := map[string]bool{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line, _, _ := strings.Cut(sc.Text(), "#")
		if w := strings.Fields(line); len(w) > 0 {
			hosts[strings.ToLower(strings.TrimSuffix(w[0], "."))] = true
		}
	}
	n.hosts, n.mtime = hosts, fi.ModTime()
}
