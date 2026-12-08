package music

import (
	"errors"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/disgoorg/snowflake/v2"
)

// Request is someone's request for a music service the bot lacks.
type Request struct {
	// Service is the name as the alarm carried it, already cut down.
	Service string       `json:"service"`
	By      snowflake.ID `json:"requested_by"`
	Channel snowflake.ID `json:"channel"`
	At      time.Time    `json:"at"`
	// Note is the requester's free text, stored only: it is never logged
	// or forwarded, and read only through the cleanroom.
	Note string `json:"note,omitempty"`
	// Notified is set once the requester was told the service is supported
	// but needs a key.
	Notified bool `json:"notified,omitempty"`
}

const (
	// RequestsPerDay caps one user's requests over any 24 hours.
	RequestsPerDay = 3
	// MaxNote bounds a stored note, in characters.
	MaxNote = 500
	// maxRequests bounds the file; past it new requests are refused.
	maxRequests = 1000
)

var (
	ErrTooManyRequests = errors.New("music: too many requests today")
	ErrRequested       = errors.New("music: service already requested")
	ErrRequestsFull    = errors.New("music: request list full")
)

// Requests holds service requests in a 0600 file of its own,
// music-requests.json, written atomically on every change.
type Requests struct {
	path string
	mu   sync.Mutex
	list []Request
}

// OpenRequests reads path; a missing file holds no requests.
func OpenRequests(path string) (*Requests, error) {
	r := &Requests{path: path}
	if err := readJSON(path, &r.list); err != nil {
		return nil, errors.New("music: unreadable request file")
	}
	return r, nil
}

// Add stores req, its note cut to MaxNote. ErrTooManyRequests when its
// requester already made RequestsPerDay in the 24 hours before req.At,
// ErrRequested when anyone already asked for the same service (by name,
// case and punctuation aside); neither stores anything.
func (r *Requests) Add(req Request) error {
	if utf8.RuneCountInString(req.Note) > MaxNote {
		req.Note = string([]rune(req.Note)[:MaxNote])
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	today := 0
	for _, o := range r.list {
		if o.By == req.By && req.At.Sub(o.At) < 24*time.Hour {
			today++
		}
	}
	switch {
	case today >= RequestsPerDay:
		return ErrTooManyRequests
	case r.has(req.Service):
		return ErrRequested
	case len(r.list) >= maxRequests:
		return ErrRequestsFull
	}
	r.list = append(r.list, req)
	if err := writeJSON(r.path, r.list); err != nil {
		r.list = r.list[:len(r.list)-1]
		return errors.New("music: could not write the request file")
	}
	return nil
}

// has needs r.mu held.
func (r *Requests) has(service string) bool {
	for _, o := range r.list {
		if fold(o.Service) == fold(service) {
			return true
		}
	}
	return false
}

// List is every request, oldest first.
func (r *Requests) List() []Request {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Request(nil), r.list...)
}

// Supported is the first service user asked for that is now known, needs a
// key and has none in keys, unless user was already told; false when there
// is none.
func (r *Requests) Supported(user snowflake.ID, keys *Keys) (Service, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, o := range r.list {
		if o.By != user || o.Notified {
			continue
		}
		s, ok := named(o.Service)
		if !ok || !s.NeedsKey() {
			continue
		}
		if keys != nil {
			if _, has := keys.Get(s); has {
				continue
			}
		}
		return s, true
	}
	return "", false
}

// Notified marks user's request for s as told; once told it stays told.
func (r *Requests) Notified(user snowflake.ID, s Service) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, o := range r.list {
		if o.By != user || o.Notified {
			continue
		}
		if n, ok := named(o.Service); ok && n == s {
			r.list[i].Notified = true
			if err := writeJSON(r.path, r.list); err != nil {
				r.list[i].Notified = false
				return errors.New("music: could not write the request file")
			}
		}
	}
	return nil
}

// named is the known service called name, by its display name or id, case
// and punctuation aside.
func named(name string) (Service, bool) {
	for _, d := range services {
		if f := fold(name); f != "" && (f == fold(d.Name) || f == fold(string(d.ID))) {
			return d.ID, true
		}
	}
	return "", false
}
