package music

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"
)

const (
	// Spacing keeps under Odesli's keyless limit of about 10 requests a minute.
	Spacing = 6 * time.Second
	// Backoff is the pause after a 429 without a Retry-After.
	Backoff = time.Minute
	// TTL is how long an answer is cached; a link with no official video
	// (or one Odesli does not know) is cached for MissTTL.
	TTL     = 24 * time.Hour
	MissTTL = 30 * time.Minute
	// Timeout bounds one request.
	Timeout   = 8 * time.Second
	maxCached = 2000
)

// DefaultBase is Odesli's public endpoint.
const DefaultBase = "https://api.song.link/v1-alpha.1/links"

// ErrRateLimited is Odesli answering 429; the client then pauses.
var ErrRateLimited = errors.New("odesli: rate limited")

type entry struct {
	v   Video
	ok  bool
	exp time.Time
}

// Client looks links up on Odesli: one request at a time, spaced, cached.
type Client struct {
	HTTP    *http.Client
	Base    string
	Spacing time.Duration

	turn chan struct{} // one request at a time; waiting callers queue here

	mu    sync.Mutex
	next  time.Time // no request before this
	cache map[string]entry
}

func NewClient() *Client {
	return &Client{HTTP: &http.Client{Timeout: Timeout}, Base: DefaultBase, Spacing: Spacing,
		turn: make(chan struct{}, 1), cache: map[string]entry{}}
}

// YouTube returns the official YouTube video for link (see Official); ok is
// false when there is none or it is not sure. It waits its turn until ctx ends.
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
	body, found, pause, err := c.fetch(ctx, link)
	if err == nil && found {
		v, ok, err = Official(body)
	}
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

// fetch does one request. found is false when Odesli does not know the link;
// pause is how long Odesli asked to be left alone.
func (c *Client) fetch(ctx context.Context, link string) (body []byte, found bool, pause time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.Base+"?url="+url.QueryEscape(link), nil)
	if err != nil {
		return nil, false, 0, err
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
		return nil, false, 0, fmt.Errorf("odesli: %s", resp.Status)
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return body, err == nil, 0, err
}
