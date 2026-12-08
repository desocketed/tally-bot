package music

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// Spacing is the pause between two lookups (each is a metadata request
	// and a search), so a busy channel never hammers YouTube Music.
	Spacing = 6 * time.Second
	// Backoff is the pause after a 429 without a Retry-After.
	Backoff = time.Minute
	// TTL is how long a found video is cached; a link with no confident
	// match is cached for MissTTL.
	TTL     = 24 * time.Hour
	MissTTL = 30 * time.Minute
	// Timeout bounds one request.
	Timeout   = 8 * time.Second
	maxCached = 2000
	maxBody   = 1 << 20
)

// UserAgent names the bot on every request. Spotify serves its meta tags to
// it like to any link previewer.
const UserAgent = "ping-groups/1.0 (+https://github.com/desocketed/ping-groups)"

// ErrRateLimited is a 429; the client then pauses.
var ErrRateLimited = errors.New("music: rate limited")

// Video is the official YouTube video found for a track.
type Video struct {
	URL     string
	Title   string
	Artists []string
}

// WatchURL is the link posted for a video. www.youtube.com rather than
// music.youtube.com: Discord shows its playable YouTube player for it, and it
// opens for everyone, with or without YouTube Music.
func WatchURL(videoID string) string { return "https://www.youtube.com/watch?v=" + videoID }

type entry struct {
	v   Video
	ok  bool
	exp time.Time
}

// Client finds official YouTube videos for music links without API keys:
// one lookup at a time, spaced, cached.
type Client struct {
	HTTP    *http.Client
	Spacing time.Duration
	// rewrite maps a request URL before it is sent; tests point it at a
	// local server.
	rewrite func(string) string

	turn chan struct{} // one lookup at a time; waiting callers queue here

	mu    sync.Mutex
	next  time.Time // no lookup before this
	cache map[string]entry
}

func NewClient() *Client {
	return &Client{HTTP: &http.Client{Timeout: Timeout}, Spacing: Spacing,
		rewrite: func(s string) string { return s },
		turn:    make(chan struct{}, 1), cache: map[string]entry{}}
}

// YouTube returns the official YouTube video for link: it reads the track's
// title and artist from the link's service, searches YouTube Music's songs
// and keeps the result only if Match is sure. ok is false otherwise. It
// waits its turn until ctx ends.
func (c *Client) YouTube(ctx context.Context, link string) (v Video, ok bool, err error) {
	if e, hit := c.cached(link); hit {
		return e.v, e.ok, nil
	}
	select {
	case c.turn <- struct{}{}:
	case <-ctx.Done():
		return Video{}, false, ctx.Err()
	}
	defer func() { <-c.turn }()
	if e, hit := c.cached(link); hit { // answered while queued
		return e.v, e.ok, nil
	}
	c.mu.Lock()
	wait := time.Until(c.next)
	c.mu.Unlock()
	if wait > 0 {
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
			return Video{}, false, ctx.Err()
		}
	}
	v, ok, pause, err := c.lookup(ctx, link)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next = time.Now().Add(max(pause, c.Spacing))
	if err != nil {
		return Video{}, false, err
	}
	ttl := TTL
	if !ok {
		ttl = MissTTL
	}
	c.store(link, entry{v: v, ok: ok, exp: time.Now().Add(ttl)})
	return v, ok, nil
}

func (c *Client) lookup(ctx context.Context, link string) (Video, bool, time.Duration, error) {
	src, ok := sourceFor(link)
	if !ok {
		return Video{}, false, 0, nil
	}
	body, found, pause, err := c.do(ctx, http.MethodGet, src.url, nil)
	if err != nil || !found {
		return Video{}, false, pause, err
	}
	t, err := src.parse(body)
	if errors.Is(err, ErrNoTrack) {
		return Video{}, false, 0, nil
	}
	if err != nil {
		return Video{}, false, 0, err
	}
	query := artists(t.Artist)[0] + " " + baseTitle(t.Title)
	body, found, pause, err = c.do(ctx, http.MethodPost, searchURL, searchBody(query))
	if err != nil || !found {
		return Video{}, false, pause, err
	}
	songs, err := ParseSearch(body)
	if err != nil {
		return Video{}, false, 0, err
	}
	s, ok := Match(t, songs)
	if !ok {
		return Video{}, false, 0, nil
	}
	return Video{URL: WatchURL(s.VideoID), Title: s.Title, Artists: s.Artists}, true, 0, nil
}

func (c *Client) cached(link string) (entry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.cache[link]
	if ok && time.Now().After(e.exp) {
		delete(c.cache, link)
		return entry{}, false
	}
	return e, ok
}

// store needs c.mu held.
func (c *Client) store(link string, e entry) {
	if len(c.cache) >= maxCached {
		now := time.Now()
		for k, old := range c.cache {
			if now.After(old.exp) {
				delete(c.cache, k)
			}
		}
		if len(c.cache) >= maxCached {
			clear(c.cache)
		}
	}
	c.cache[link] = e
}

// do sends one request. found is false for a 404 or 400 (the service does
// not know it); pause is how long a 429 asked to be left alone.
func (c *Client) do(ctx context.Context, method, url string, body []byte) (b []byte, found bool, pause time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, method, c.rewrite(url), bytes.NewReader(body))
	if err != nil {
		return nil, false, 0, err
	}
	req.Header.Set("User-Agent", UserAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, false, 0, err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusTooManyRequests:
		pause = Backoff
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
			pause = time.Duration(s) * time.Second
		}
		return nil, false, pause, ErrRateLimited
	case http.StatusNotFound, http.StatusBadRequest:
		return nil, false, 0, nil
	default:
		return nil, false, 0, fmt.Errorf("music: %s %s: %s", method, host(url), resp.Status)
	}
	b, err = io.ReadAll(io.LimitReader(resp.Body, maxBody))
	return b, err == nil, 0, err
}

// host is the host of url, for errors without the query.
func host(url string) string {
	h := strings.TrimPrefix(strings.TrimPrefix(url, "https://"), "http://")
	h, _, _ = strings.Cut(h, "/")
	return h
}
