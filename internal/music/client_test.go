package music

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// testClient sends every request to h, which sees the original host in
// X-Host; it counts requests.
func testClient(t *testing.T, h http.HandlerFunc) (*Client, *atomic.Int32) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.UserAgent() != UserAgent {
			t.Errorf("user agent %q", r.UserAgent())
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	c := NewClient()
	c.Spacing = 0
	c.rewrite = func(s string) string {
		u, _ := url.Parse(s)
		return srv.URL + "/" + u.Host + u.RequestURI()
	}
	return c, &calls
}

func fixture(t *testing.T, name string) []byte {
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestYouTubeSpotify(t *testing.T) {
	page, search := fixture(t, "spotify_meta.html"), fixture(t, "ytm_search.json")
	c, calls := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/open.spotify.com/track/4PTG3Z6ehGkBFwjybzWkR8":
			w.Write(page)
		case r.Method == http.MethodPost && r.URL.Path == "/music.youtube.com/youtubei/v1/search":
			var body struct {
				Context struct {
					Client struct{ ClientName string } `json:"client"`
				} `json:"context"`
				Query, Params string
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Context.Client.ClientName != "WEB_REMIX" ||
				body.Query != "Rick Astley Never Gonna Give You Up" || body.Params != songsParams {
				t.Errorf("search body %+v (%v)", body, err)
			}
			w.Write(search)
		case r.URL.Path == "/itunes.apple.com/search" && r.URL.Query().Get("entity") == "song":
			w.Write(fixture(t, "itunes_search.json"))
		case r.URL.Path == "/api.deezer.com/search" && r.URL.Query().Get("q") == `artist:"Rick Astley" track:"Never Gonna Give You Up"`:
			w.Write(fixture(t, "deezer_search.json"))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	})
	const link = "https://open.spotify.com/track/4PTG3Z6ehGkBFwjybzWkR8?si=abc"
	for range 2 {
		v, ok, err := c.YouTube(context.Background(), link)
		if err != nil || !ok || v.URL != "https://www.youtube.com/watch?v=lYBUbBu4W08" {
			t.Fatalf("got %+v %v %v", v, ok, err)
		}
	}
	// Rebuilt from its key, the link hits the same cache entry.
	r, err := c.Resolve(context.Background(), "https://open.spotify.com/track/4PTG3Z6ehGkBFwjybzWkR8")
	if err != nil {
		t.Fatal(err)
	}
	want := map[Service]string{
		Spotify:      "https://open.spotify.com/track/4PTG3Z6ehGkBFwjybzWkR8",
		YouTubeMusic: "https://music.youtube.com/watch?v=lYBUbBu4W08",
		Apple:        "https://music.apple.com/us/album/never-gonna-give-you-up/1559885420?i=1559885421",
		Deezer:       "https://www.deezer.com/track/3786363472",
	}
	if r.Key != "sp:4PTG3Z6ehGkBFwjybzWkR8" || r.From != Spotify || !maps.Equal(r.Links, want) {
		t.Errorf("got %+v", r)
	}
	if n := calls.Load(); n != 4 {
		t.Errorf("%d requests, want 4 (one lookup, then the cache)", n)
	}
}

func TestResolveCatalogFailureDropsOnlyThatService(t *testing.T) {
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/open.spotify.com/"):
			w.Write(fixture(t, "spotify_meta.html"))
		case strings.HasPrefix(r.URL.Path, "/music.youtube.com/"):
			w.Write(fixture(t, "ytm_search.json"))
		case strings.HasPrefix(r.URL.Path, "/itunes.apple.com/"):
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.Write([]byte(`{"data":[]}`))
		}
	})
	r, err := c.Resolve(context.Background(), "https://open.spotify.com/track/4PTG3Z6ehGkBFwjybzWkR8")
	if err != nil || !r.Found {
		t.Fatalf("%+v %v", r, err)
	}
	if _, ok := r.Links[Apple]; ok {
		t.Error("apple failed, yet linked")
	}
	if _, ok := r.Links[Deezer]; ok {
		t.Error("deezer had no results, yet linked")
	}
}

func TestYouTubeNoMatchCached(t *testing.T) {
	search := fixture(t, "ytm_search.json")
	c, calls := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api.deezer.com/") {
			w.Write(fixture(t, "deezer_track.json")) // Daft Punk: not in the Rick Astley results
			return
		}
		w.Write(search)
	})
	for range 2 {
		if _, ok, err := c.YouTube(context.Background(), "https://www.deezer.com/track/3135556"); ok || err != nil {
			t.Fatalf("ok %v err %v", ok, err)
		}
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("%d requests, want 2", n)
	}
}

func TestYouTubeUnknownTrack(t *testing.T) {
	c, calls := testClient(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	if _, ok, err := c.YouTube(context.Background(), "https://tidal.com/browse/track/1"); ok || err != nil {
		t.Fatalf("ok %v err %v", ok, err)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("%d requests, want 1: no search without a track", n)
	}
}

func TestYouTubeRateLimitPauses(t *testing.T) {
	c, calls := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	link := "https://open.spotify.com/track/a"
	if _, _, err := c.YouTube(context.Background(), link); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err = %v", err)
	}
	// Not cached, and the next caller waits out the pause until its deadline.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, _, err := c.YouTube(ctx, link); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want deadline", err)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}
