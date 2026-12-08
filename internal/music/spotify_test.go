package music

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

var testKey = SpotifyKey{ClientID: "cid-123", Secret: "s3cr3t-value"}

func spotifyClient(t *testing.T, h http.HandlerFunc) (*SpotifyClient, *atomic.Int32) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.UserAgent() != UserAgent {
			t.Errorf("user agent %q", r.UserAgent())
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	c := NewSpotifyClient()
	c.Spacing = 0
	c.rewrite = func(s string) string {
		u, _ := url.Parse(s)
		return srv.URL + "/" + u.Host + u.RequestURI()
	}
	return c, &calls
}

func tokenHandler(t *testing.T, w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Path != "/accounts.spotify.com/api/token" {
		return false
	}
	id, secret, ok := r.BasicAuth()
	_ = r.ParseForm()
	if !ok || id != testKey.ClientID || secret != testKey.Secret || r.PostForm.Get("grant_type") != "client_credentials" {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":"invalid_client"}`))
		return true
	}
	w.Write([]byte(`{"access_token":"tok","token_type":"Bearer","expires_in":3600}`))
	return true
}

func TestSpotifySearchFixture(t *testing.T) {
	c, calls := spotifyClient(t, func(w http.ResponseWriter, r *http.Request) {
		if tokenHandler(t, w, r) {
			return
		}
		if r.URL.Path != "/api.spotify.com/v1/search" || r.Header.Get("Authorization") != "Bearer tok" ||
			r.URL.Query().Get("type") != "track" ||
			r.URL.Query().Get("q") != `track:"Never Gonna Give You Up" artist:"Rick Astley"` {
			t.Errorf("unexpected %s %v", r.URL, r.Header)
		}
		w.Write(fixture(t, "spotify_search.json"))
	})
	for range 2 {
		link, ok, err := c.Search(context.Background(), testKey, rick)
		if err != nil || !ok || link != "https://open.spotify.com/track/4PTG3Z6ehGkBFwjybzWkR8" {
			t.Fatalf("got %q %v %v (the live version is not the track)", link, ok, err)
		}
	}
	if n := calls.Load(); n != 2 {
		t.Errorf("%d requests, want a token and one search", n)
	}
}

func TestSpotifyValidate(t *testing.T) {
	c, _ := spotifyClient(t, func(w http.ResponseWriter, r *http.Request) { tokenHandler(t, w, r) })
	if err := c.Validate(context.Background(), testKey); err != nil {
		t.Errorf("good key: %v", err)
	}
	bad := SpotifyKey{ClientID: "cid-123", Secret: "wrong"}
	err := c.Validate(context.Background(), bad)
	if !errors.Is(err, ErrBadKey) {
		t.Errorf("bad key: %v", err)
	}
	if strings.Contains(err.Error(), "wrong") || strings.Contains(err.Error(), "cid-123") {
		t.Errorf("error holds the key: %v", err)
	}
	if err := c.Validate(context.Background(), SpotifyKey{}); !errors.Is(err, ErrBadKey) {
		t.Errorf("empty key: %v", err)
	}
}

func TestSpotifyKeyNeverPrints(t *testing.T) {
	var b strings.Builder
	slog.New(slog.NewTextHandler(&b, nil)).Info("x", "key", testKey, "ptr", &testKey)
	slog.New(slog.NewJSONHandler(&b, nil)).Info("x", "key", testKey)
	fmt.Fprintf(&b, "%v %+v %#v %s %q", testKey, testKey, testKey, testKey, testKey)
	if out := b.String(); strings.Contains(out, testKey.Secret) || strings.Contains(out, testKey.ClientID) {
		t.Errorf("key leaked: %s", out)
	}
}

func TestSecretNeverPrints(t *testing.T) {
	var b strings.Builder
	k := Secret{"token": "tok-456"}
	c := Contributed{Key: k, By: 1}
	slog.New(slog.NewTextHandler(&b, nil)).Info("x", "key", k, "c", c)
	slog.New(slog.NewJSONHandler(&b, nil)).Info("x", "key", k, "c", c)
	fmt.Fprintf(&b, "%v %+v %#v %s %q %v %+v", k, k, k, k, k, c, c)
	if out := b.String(); strings.Contains(out, "tok-456") {
		t.Errorf("key leaked: %s", out)
	}
}
