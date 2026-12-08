package music

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func testClient(t *testing.T, h http.HandlerFunc) (*Client, *atomic.Int32) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	c := NewClient()
	c.Base, c.Spacing = srv.URL, 0
	return c, &calls
}

func TestYouTubeCaches(t *testing.T) {
	fixture, err := os.ReadFile("testdata/official_topic.json")
	if err != nil {
		t.Fatal(err)
	}
	const link = "https://open.spotify.com/track/a?si=1"
	c, calls := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("url"); got != link {
			t.Errorf("url param = %q", got)
		}
		w.Write(fixture)
	})
	for range 2 {
		v, ok, err := c.YouTube(context.Background(), link)
		if err != nil || !ok || v.URL != "https://www.youtube.com/watch?v=lYBUbBu4W08" {
			t.Fatalf("got %+v %v %v", v, ok, err)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}

func TestYouTubeNotFoundCached(t *testing.T) {
	c, calls := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "nope", http.StatusNotFound)
	})
	for range 2 {
		if _, ok, err := c.YouTube(context.Background(), "x"); ok || err != nil {
			t.Fatalf("ok %v err %v", ok, err)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}

func TestYouTubeRateLimitPauses(t *testing.T) {
	c, calls := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	if _, _, err := c.YouTube(context.Background(), "a"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err = %v", err)
	}
	// Not cached, and the next caller waits out the pause until its deadline.
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, _, err := c.YouTube(ctx, "a"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want deadline", err)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}
