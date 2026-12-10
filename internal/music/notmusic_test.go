package music

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNotMusic(t *testing.T) {
	p := filepath.Join(t.TempDir(), "hosts")
	write := func(s string, at time.Time) {
		t.Helper()
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	t0 := time.Now()
	write("# header\nExample.com  just a blog\n\nfoo.org # note\n", t0)
	n := OpenNotMusic(p)
	for h, want := range map[string]bool{
		"example.com": true, "www.example.com": true, "A.B.EXAMPLE.com": true, "foo.org": true,
		"notexample.com": false, "com": false, "bar.org": false, "": false,
	} {
		if got := n.Has(h); got != want {
			t.Errorf("Has(%q) = %v, want %v", h, got, want)
		}
	}
	write("bar.org\n", t0.Add(time.Minute))
	if !n.Has("bar.org") || n.Has("example.com") {
		t.Error("edit not picked up")
	}
	if OpenNotMusic("").Has("bar.org") || (*NotMusic)(nil).Has("x") || OpenNotMusic(p+"x").Has("bar.org") {
		t.Error("absent list matches")
	}
}

func TestFirstSkippedNotMusic(t *testing.T) {
	not := func(h string) bool { return h == "example.com" }
	s, ok := FirstSkipped("https://example.com/a https://other.org/b", false, not)
	if !ok || s.Host != "other.org" {
		t.Errorf("got %+v %v", s, ok)
	}
	if _, ok := FirstSkipped("https://example.com/a", false, not); ok {
		t.Error("listed host skipped")
	}
	if s, ok := FirstSkipped("https://open.spotify.com/album/x", false, func(string) bool { return true }); !ok || s.Reason != NotATrack {
		t.Errorf("known host affected: %+v", s)
	}
}
