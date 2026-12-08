package music

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrefsSaveAndClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "music-prefs.json")
	p, err := OpenPrefs(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.Get(7); ok {
		t.Error("empty prefs")
	}
	if err := p.Set(7, Deezer); err != nil {
		t.Fatal(err)
	}
	if err := p.Set(8, Tidal); err == nil {
		t.Error("tidal is not a service to save")
	}
	re, err := OpenPrefs(path)
	if err != nil {
		t.Fatal(err)
	}
	if s, ok := re.Get(7); !ok || s != Deezer {
		t.Errorf("after reopening: %q %v", s, ok)
	}
	if err := re.Clear(7); err != nil {
		t.Fatal(err)
	}
	re, _ = OpenPrefs(path)
	if _, ok := re.Get(7); ok {
		t.Error("cleared choice came back")
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".state-*")); len(left) > 0 {
		t.Errorf("temporary files left: %v", left)
	}
}

func TestKeysFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "music-keys.json")
	k, err := OpenKeys(path)
	if err != nil {
		t.Fatal(err)
	}
	sec := Secret{"client_id": " cid-123 ", "client_secret": "s3cr3t-value"}
	if err := k.Set(Spotify, Contributed{Key: Secret{"client_id": "x"}, By: 42}); err == nil {
		t.Error("incomplete key stored")
	}
	if err := k.Set(Deezer, Contributed{Key: sec, By: 42}); err == nil {
		t.Error("key stored for a keyless service")
	}
	c := Contributed{Key: sec, By: 42, At: time.Unix(1, 0).UTC()}
	if err := k.Set(Spotify, c); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v %v", st.Mode(), err)
	}
	re, err := OpenKeys(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := re.Get(Spotify); !ok || got.Key["client_id"] != "cid-123" || got.Key["client_secret"] != "s3cr3t-value" || got.By != 42 || !got.At.Equal(c.At) {
		t.Errorf("after reopening: %v", ok)
	}
	if err := re.Remove(Spotify); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), "s3cr3t-value") {
		t.Error("removed key still on disk")
	}
	if _, ok := re.Get(Spotify); ok {
		t.Error("removed key still held")
	}
}

// TestKeysFileBefore reads the file the Spotify-only store wrote, and keeps
// entries of services it does not know.
func TestKeysFileBefore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "music-keys.json")
	old := `{"spotify":{"client_id":"cid","client_secret":"sec","contributed_by":"42","contributed_at":"2026-12-01T00:00:00Z"},` +
		`"future":{"token":"t"}}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	k, err := OpenKeys(path)
	if err != nil {
		t.Fatal(err)
	}
	if c, ok := k.Get(Spotify); !ok || c.Key["client_secret"] != "sec" || c.By != 42 {
		t.Fatalf("old spotify key: %v", ok)
	}
	if err := k.Remove(Spotify); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); !strings.Contains(string(b), `"future":{"token":"t"}`) {
		t.Errorf("unknown service dropped: %s", b)
	}
}
