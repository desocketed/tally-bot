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
	c := Contributed{Key: testKey, By: 42, At: time.Unix(1, 0).UTC()}
	if err := k.SetSpotify(c); err != nil {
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
	if got, ok := re.Spotify(); !ok || got.Key != testKey || got.By != 42 {
		t.Errorf("after reopening: %v", ok)
	}
	if err := re.RemoveSpotify(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if strings.Contains(string(b), testKey.Secret) {
		t.Error("removed key still on disk")
	}
	if _, ok := re.Spotify(); ok {
		t.Error("removed key still held")
	}
}
