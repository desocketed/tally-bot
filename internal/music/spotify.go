package music

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// SpotifyKey is a contributed Spotify app's client credentials. It prints and
// logs as "[redacted]" however it is formatted, so it cannot leak by a log
// line or an error.
type SpotifyKey struct {
	ClientID string
	Secret   string
}

const redacted = "[redacted]"

func (SpotifyKey) String() string               { return redacted }
func (SpotifyKey) GoString() string             { return redacted }
func (SpotifyKey) LogValue() slog.Value         { return slog.StringValue(redacted) }
func (SpotifyKey) Format(f fmt.State, _ rune)   { _, _ = f.Write([]byte(redacted)) }
func (SpotifyKey) MarshalText() ([]byte, error) { return []byte(redacted), nil }
func (k SpotifyKey) valid() bool                { return k.ClientID != "" && k.Secret != "" }

// ErrBadKey is a key Spotify refused.
var ErrBadKey = errors.New("spotify: key refused")

const (
	spotifyTokenURL  = "https://accounts.spotify.com/api/token"
	spotifySearchURL = "https://api.spotify.com/v1/search"
	// SpotifySpacing is the pause between two Spotify requests.
	SpotifySpacing = time.Second
)

// SpotifyClient searches Spotify with the client-credentials flow, search
// only: one request at a time, spaced, results cached by track.
type SpotifyClient struct {
	HTTP    *http.Client
	Spacing time.Duration
	rewrite func(string) string

	turn chan struct{}

	mu       sync.Mutex
	next     time.Time
	token    string
	tokenFor string // the client id the token belongs to
	tokenExp time.Time
	cache    map[string]entry
}

func NewSpotifyClient() *SpotifyClient {
	return &SpotifyClient{HTTP: &http.Client{Timeout: Timeout}, Spacing: SpotifySpacing,
		rewrite: func(s string) string { return s },
		turn:    make(chan struct{}, 1), cache: map[string]entry{}}
}

// Validate asks Spotify for a token with k; ErrBadKey if it refuses.
func (c *SpotifyClient) Validate(ctx context.Context, k SpotifyKey) error {
	if !k.valid() {
		return ErrBadKey
	}
	if err := c.wait(ctx); err != nil {
		return err
	}
	defer func() { <-c.turn }()
	_, err := c.newToken(ctx, k)
	return err
}

// Forget drops the token and cache, after a key is removed.
func (c *SpotifyClient) Forget() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.token, c.tokenFor = "", ""
	clear(c.cache)
}

// Search returns the Spotify link of t, if Best is sure of one among the top
// search results.
func (c *SpotifyClient) Search(ctx context.Context, k SpotifyKey, t Track) (string, bool, error) {
	ck := fold(t.Title) + "|" + fold(t.Artist)
	c.mu.Lock()
	e, hit := c.cache[ck]
	c.mu.Unlock()
	if hit && time.Now().Before(e.exp) {
		return e.r.Links[Spotify], e.r.Found, nil
	}
	if err := c.wait(ctx); err != nil {
		return "", false, err
	}
	defer func() { <-c.turn }()
	tok, err := c.tokenOf(ctx, k)
	if err != nil {
		return "", false, err
	}
	q := `track:"` + baseTitle(t.Title) + `" artist:"` + artists(t.Artist)[0] + `"`
	u := spotifySearchURL + "?" + url.Values{"q": {q}, "type": {"track"}, "limit": {"5"}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.rewrite(u), nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	b, found, pause, err := send(c.HTTP, req)
	c.pause(pause)
	if err != nil || !found {
		if hasStatus(err, http.StatusUnauthorized) {
			c.Forget()
		}
		return "", false, err
	}
	cands, err := ParseSpotifySearch(b)
	if err != nil {
		return "", false, err
	}
	best, ok := Best(t, cands)
	r, ttl := Result{Found: ok, Links: map[Service]string{Spotify: best.URL}}, TTL
	if !ok {
		ttl = MissTTL
	}
	c.mu.Lock()
	if len(c.cache) >= maxCached {
		clear(c.cache)
	}
	c.cache[ck] = entry{r: r, exp: time.Now().Add(ttl)}
	c.mu.Unlock()
	return best.URL, ok, nil
}

// ParseSpotifySearch reads a track search answer as candidates, in order.
func ParseSpotifySearch(b []byte) ([]Candidate, error) {
	var r struct {
		Tracks struct {
			Items []struct {
				Name    string `json:"name"`
				Artists []struct {
					Name string `json:"name"`
				} `json:"artists"`
				URLs struct {
					Spotify string `json:"spotify"`
				} `json:"external_urls"`
			} `json:"items"`
		} `json:"tracks"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	var out []Candidate
	for _, it := range r.Tracks.Items {
		c := Candidate{Title: it.Name, URL: it.URLs.Spotify}
		for _, a := range it.Artists {
			c.Artists = append(c.Artists, a.Name)
		}
		out = append(out, c)
	}
	return out, nil
}

// wait takes the turn and waits out the spacing; the caller releases the turn.
func (c *SpotifyClient) wait(ctx context.Context) error {
	select {
	case c.turn <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	c.mu.Lock()
	d := time.Until(c.next)
	c.mu.Unlock()
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		<-c.turn
		return ctx.Err()
	}
}

func (c *SpotifyClient) pause(p time.Duration) {
	c.mu.Lock()
	c.next = time.Now().Add(max(p, c.Spacing))
	c.mu.Unlock()
}

// tokenOf returns a live token for k, asking for one when needed.
func (c *SpotifyClient) tokenOf(ctx context.Context, k SpotifyKey) (string, error) {
	c.mu.Lock()
	tok := c.token
	ok := tok != "" && c.tokenFor == k.ClientID && time.Now().Before(c.tokenExp)
	c.mu.Unlock()
	if ok {
		return tok, nil
	}
	return c.newToken(ctx, k)
}

// newToken runs the client-credentials flow. Its errors never hold the key.
func (c *SpotifyClient) newToken(ctx context.Context, k SpotifyKey) (string, error) {
	form := url.Values{"grant_type": {"client_credentials"}}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.rewrite(spotifyTokenURL), strings.NewReader(form))
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(k.ClientID, k.Secret)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	b, found, pause, err := send(c.HTTP, req)
	c.pause(pause)
	if hasStatus(err, http.StatusUnauthorized) {
		return "", ErrBadKey
	}
	if err != nil {
		return "", err
	}
	if !found { // 400: invalid_client
		return "", ErrBadKey
	}
	var r struct {
		Token   string `json:"access_token"`
		Expires int    `json:"expires_in"`
	}
	if err := json.Unmarshal(b, &r); err != nil || r.Token == "" {
		return "", errors.New("spotify: no token in the answer")
	}
	c.mu.Lock()
	c.token, c.tokenFor = r.Token, k.ClientID
	c.tokenExp = time.Now().Add(time.Duration(r.Expires)*time.Second - time.Minute)
	c.mu.Unlock()
	return r.Token, nil
}
