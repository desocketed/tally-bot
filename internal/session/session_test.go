package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func saved(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.json")
	s, err := New("abc", 42, "wss://resume.example", t0)
	if err != nil {
		t.Fatal(err)
	}
	if err := Save(path, s); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRoundTripOnce(t *testing.T) {
	path := saved(t)
	s, ok := Take(path, t0.Add(10*time.Second))
	if !ok || s.ID != "abc" || s.Sequence != 42 || s.ResumeURL != "wss://resume.example" {
		t.Fatalf("got %+v %v", s, ok)
	}
	if _, ok := Take(path, t0.Add(10*time.Second)); ok {
		t.Fatal("session resumed twice")
	}
}

func TestExpired(t *testing.T) {
	path := saved(t)
	if _, ok := Take(path, t0.Add(TTL+time.Second)); ok {
		t.Fatal("expired session taken")
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("expired file left behind")
	}
}

func TestFutureRejected(t *testing.T) {
	if _, ok := Take(saved(t), t0.Add(-time.Minute)); ok {
		t.Fatal("future-dated session taken")
	}
}

func TestMissingAndGarbage(t *testing.T) {
	dir := t.TempDir()
	if _, ok := Take(filepath.Join(dir, "none"), t0); ok {
		t.Fatal("took a missing file")
	}
	p := filepath.Join(dir, "bad")
	if err := os.WriteFile(p, []byte(`{"id":"x","sequence":0}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := Take(p, t0); ok {
		t.Fatal("took an invalid session")
	}
}

func TestNewRefusesInvalid(t *testing.T) {
	for _, c := range []struct {
		id  string
		seq int
		url string
	}{{"", 1, "wss://x"}, {"a", 0, "wss://x"}, {"a", 1, ""}, {"a", 1, "http://x"}} {
		if _, err := New(c.id, c.seq, c.url, t0); err == nil {
			t.Errorf("%+v accepted", c)
		}
	}
}
