package music

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/disgoorg/snowflake/v2"
)

func TestRequestsLimitAndDedupe(t *testing.T) {
	path := filepath.Join(t.TempDir(), "music-requests.json")
	r, err := OpenRequests(path)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Unix(1_000_000, 0).UTC()
	add := func(by int, service string, at time.Duration) error {
		return r.Add(Request{Service: service, By: snowflake.ID(by), Channel: 9, At: t0.Add(at), Note: "n"})
	}
	if err := add(1, "Qobuz", 0); err != nil {
		t.Fatal(err)
	}
	for _, dup := range []string{"Qobuz", "qobuz", "QO-BUZ"} {
		if err := add(2, dup, time.Minute); !errors.Is(err, ErrRequested) {
			t.Errorf("%q: %v", dup, err)
		}
	}
	if err := add(1, "Bandcamp", time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := add(1, "Napster", 2*time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := add(1, "Pandora", 3*time.Hour); !errors.Is(err, ErrTooManyRequests) {
		t.Errorf("fourth today: %v", err)
	}
	if err := add(2, "Pandora", 3*time.Hour); err != nil {
		t.Errorf("another user: %v", err)
	}
	if err := add(1, "Tidal Max", 24*time.Hour); err != nil {
		t.Errorf("a day after the first: %v", err)
	}

	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v %v", st.Mode(), err)
	}
	re, err := OpenRequests(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := re.List(); len(got) != 5 || got[0].Service != "Qobuz" || got[0].Note != "n" || !got[0].At.Equal(t0) {
		t.Errorf("after reopening: %+v", got)
	}
}

func TestRequestNoteBounded(t *testing.T) {
	r, _ := OpenRequests(filepath.Join(t.TempDir(), "r.json"))
	if err := r.Add(Request{Service: "X", By: 1, Note: strings.Repeat("é", MaxNote+10)}); err != nil {
		t.Fatal(err)
	}
	if n := []rune(r.List()[0].Note); len(n) != MaxNote {
		t.Errorf("note of %d", len(n))
	}
}

func TestSupported(t *testing.T) {
	dir := t.TempDir()
	r, _ := OpenRequests(filepath.Join(dir, "r.json"))
	keys, _ := OpenKeys(filepath.Join(dir, "k.json"))
	_ = r.Add(Request{Service: "Deezer", By: 1})  // supported, keyless
	_ = r.Add(Request{Service: "Qobuz", By: 1})   // unknown
	_ = r.Add(Request{Service: "spotify", By: 2}) // someone else's
	if s, ok := r.Supported(1, keys); ok {
		t.Errorf("nothing keyed asked for: %v", s)
	}
	if err := r.Add(Request{Service: "Spotify", By: 1}); !errors.Is(err, ErrRequested) {
		t.Fatal(err)
	}
	if s, ok := r.Supported(2, keys); !ok || s != Spotify {
		t.Fatalf("spotify: %v %v", s, ok)
	}
	if err := keys.Set(Spotify, Contributed{Key: Secret{"client_id": "a", "client_secret": "b"}}); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.Supported(2, keys); ok {
		t.Error("told while a key exists")
	}
	_ = keys.Remove(Spotify)
	if err := r.Notified(2, Spotify); err != nil {
		t.Fatal(err)
	}
	re, _ := OpenRequests(filepath.Join(dir, "r.json"))
	if _, ok := re.Supported(2, keys); ok {
		t.Error("told twice")
	}
}
