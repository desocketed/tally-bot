package music

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	neturl "net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"tally-bot/internal/logging"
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
const UserAgent = "tally-bot/1.0"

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

// Result is everything found for one track.
type Result struct {
	Key     string  // the track key, see Key
	From    Service // the posted link's service
	Track   Track   // as the posted link's service names it
	YouTube Video   // valid when Found
	Found   bool    // a confident YouTube match
	// Links holds the posted link under From and every confident match of
	// the keyless services (YouTube Music, Apple Music, Deezer).
	Links map[Service]string
}

type entry struct {
	r   Result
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

// YouTube returns the official YouTube video for link, see Resolve.
func (c *Client) YouTube(ctx context.Context, link string) (v Video, ok bool, err error) {
	r, err := c.Resolve(ctx, link)
	return r.YouTube, r.Found, err
}

// Resolve looks link's track up: it reads the title and artist from the
// link's service and searches YouTube Music's songs, keeping the result only
// if Match is sure. With a YouTube match it also searches the iTunes and
// Deezer catalogs, keeping what Best is sure of; a failure there only drops
// that service. Results are cached by track key, so a link rebuilt from its
// key hits the cache. It waits its turn until ctx ends.
func (c *Client) Resolve(ctx context.Context, link string) (Result, error) {
	key := Key(link)
	if key == "" {
		key = link
	} else if canon, _, ok := FromKey(key); ok {
		link = canon
	}
	if e, hit := c.cached(key); hit {
		return e.r, nil
	}
	select {
	case c.turn <- struct{}{}:
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
	defer func() { <-c.turn }()
	if e, hit := c.cached(key); hit { // answered while queued
		return e.r, nil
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
			return Result{}, ctx.Err()
		}
	}
	r, pause, err := c.lookup(ctx, link)
	r.Key = key
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next = time.Now().Add(max(pause, c.Spacing))
	if err != nil {
		return Result{}, err
	}
	ttl := TTL
	if !r.Found {
		ttl = MissTTL
	}
	c.store(key, entry{r: r, exp: time.Now().Add(ttl)})
	return r, nil
}

func (c *Client) lookup(ctx context.Context, link string) (Result, time.Duration, error) {
	r := Result{Links: map[Service]string{}}
	key := Key(link)
	if _, s, ok := FromKey(key); ok {
		r.From = s
		r.Links[s] = link
	}
	if r.From == YouTubeMusic {
		return c.lookupVideo(ctx, r, strings.TrimPrefix(key, youTubeMusicDef.Short+":"))
	}
	src, ok := sourceFor(link)
	if !ok {
		return r, 0, nil
	}
	body, found, pause, err := c.do(ctx, http.MethodGet, src.url, nil)
	if err != nil || !found {
		return r, pause, err
	}
	t, err := src.parse(body)
	if errors.Is(err, ErrNoTrack) {
		return r, 0, nil
	}
	if err != nil {
		return r, 0, err
	}
	r.Track = t
	s, ok, pause, err := c.search(ctx, t)
	if err != nil || !ok {
		return r, pause, err
	}
	return r, max(pause, c.catalogs(ctx, &r, s)), nil
}

// search finds t among YouTube Music's songs, keeping only what Match is
// sure of.
func (c *Client) search(ctx context.Context, t Track) (Song, bool, time.Duration, error) {
	body, found, pause, err := c.do(ctx, http.MethodPost, searchURL, searchBody(searchQuery(t)))
	if err != nil || !found {
		return Song{}, false, pause, err
	}
	songs, err := ParseSearch(body)
	if err != nil {
		return Song{}, false, 0, err
	}
	s, ok := Match(t, songs)
	return s, ok, 0, nil
}

// lookupVideo looks a posted YouTube video up: YouTube Music's watch queue
// names it, and an official track (Song.Official) is the match itself. An
// upload (an artist's own channel, a lyric video) is searched for among the
// songs by its title and channel, so it matches only when Match is sure the
// channel is the track's artist and the title the same version; covers and
// other videos stay unfound, logged at debug level only.
func (c *Client) lookupVideo(ctx context.Context, r Result, videoID string) (Result, time.Duration, error) {
	body, found, pause, err := c.do(ctx, http.MethodPost, nextURL, nextBody(videoID))
	if err != nil || !found {
		return r, pause, err
	}
	s, err := ParseNext(body, videoID)
	if errors.Is(err, ErrNoTrack) {
		slog.Debug("music: not a music track", "video", videoID)
		return r, 0, nil
	}
	if err != nil {
		return r, 0, err
	}
	if !s.Official() {
		var ok bool
		s, ok, pause, err = c.search(ctx, Track{Title: s.Title, Artist: strings.Join(s.Artists, ", ")})
		if err != nil || !ok {
			slog.Debug("music: upload matches no track", "video", videoID, logging.KeyErr, err)
			return r, pause, err
		}
	}
	r.Track = Track{Title: s.Title, Artist: strings.Join(s.Artists, ", ")}
	return r, max(pause, c.catalogs(ctx, &r, s)), nil
}

// catalogs records s as r's YouTube match, then searches the keyless
// catalogs of the other services for r.Track, keeping what Best is sure of;
// a failure there only drops that service. It returns the longest pause a
// service asked for.
func (c *Client) catalogs(ctx context.Context, r *Result, s Song) (pause time.Duration) {
	t := r.Track
	r.YouTube, r.Found = Video{URL: WatchURL(s.VideoID), Title: s.Title, Artists: s.Artists}, true
	r.Links[YouTubeMusic] = YouTubeMusicURL(s.VideoID)
	for _, d := range services {
		if _, own := r.Links[d.ID]; own || d.Search == nil {
			continue
		}
		body, found, p, err := c.do(ctx, http.MethodGet, d.Search.URL(t), nil)
		pause = max(pause, p)
		if err != nil || !found {
			if err != nil {
				slog.Warn("music: catalog search", "service", d.ID, logging.KeyErr, err)
			}
			continue
		}
		cands, err := d.Search.Parse(body)
		if err != nil {
			slog.Warn("music: catalog answer", "service", d.ID, logging.KeyErr, err)
			continue
		}
		if best, ok := Best(t, cands); ok {
			r.Links[d.ID] = best.URL
		}
	}
	return pause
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
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return send(c.HTTP, req)
}

// send sends req with the bot's User-Agent. found is false for a 404 or 400
// (the service does not know it); pause is how long a 429 asked to be left
// alone. Errors name the method, host and status only.
func send(hc *http.Client, req *http.Request) (b []byte, found bool, pause time.Duration, err error) {
	method, url := req.Method, req.URL.String()
	req.Header.Set("User-Agent", UserAgent)
	resp, err := hc.Do(req)
	if err != nil {
		var ue *neturl.Error
		if errors.As(err, &ue) {
			err = ue.Err // drop the URL, which may hold a query
		}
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
		return nil, false, 0, &StatusError{Code: resp.StatusCode, msg: fmt.Sprintf("music: %s %s: %s", method, host(url), resp.Status)}
	}
	b, err = io.ReadAll(io.LimitReader(resp.Body, maxBody))
	return b, err == nil, 0, err
}

// StatusError is an answer with an unexpected status.
type StatusError struct {
	Code int
	msg  string
}

func (e *StatusError) Error() string { return e.msg }

// hasStatus reports whether err is a StatusError with code.
func hasStatus(err error, code int) bool {
	var se *StatusError
	return errors.As(err, &se) && se.Code == code
}

// host is the host of url, for errors without the query.
func host(url string) string {
	h := strings.TrimPrefix(strings.TrimPrefix(url, "https://"), "http://")
	h, _, _ = strings.Cut(h, "/")
	return h
}
