// Package session saves a gateway session at shutdown so the next start can
// resume it instead of identifying. A Session is only handed out by Take, and
// only when it is valid and fresh.
package session

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// TTL is how long a saved session stays worth resuming. Discord drops idle
// sessions soon after the close, so a longer gap would only fail the resume.
const TTL = 60 * time.Second

// Session is what the gateway needs to resume.
type Session struct {
	ID        string    `json:"id"`
	Sequence  int       `json:"sequence"`
	ResumeURL string    `json:"resume_url"`
	SavedAt   time.Time `json:"saved_at"`
}

var ErrInvalid = errors.New("invalid saved session")

// New builds a Session, refusing values the gateway could not resume with.
func New(id string, sequence int, resumeURL string, now time.Time) (Session, error) {
	s := Session{ID: id, Sequence: sequence, ResumeURL: resumeURL, SavedAt: now}
	if err := s.validate(); err != nil {
		return Session{}, err
	}
	return s, nil
}

func (s Session) validate() error {
	switch {
	case s.ID == "":
		return fmt.Errorf("%w: no id", ErrInvalid)
	case s.Sequence <= 0:
		return fmt.Errorf("%w: sequence %d", ErrInvalid, s.Sequence)
	case !strings.HasPrefix(s.ResumeURL, "wss://"):
		return fmt.Errorf("%w: resume url is not wss", ErrInvalid)
	case s.SavedAt.IsZero():
		return fmt.Errorf("%w: no save time", ErrInvalid)
	}
	return nil
}

// Save writes s to path atomically.
func Save(path string, s Session) error {
	if err := s.validate(); err != nil {
		return err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Take reads and deletes the saved session at path, so a session is resumed at
// most once. It reports false when there is none, or it is invalid, expired
// or dated in the future.
func Take(path string, now time.Time) (Session, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return Session{}, false
	}
	_ = os.Remove(path)
	var s Session
	if json.Unmarshal(b, &s) != nil || s.validate() != nil {
		return Session{}, false
	}
	if age := now.Sub(s.SavedAt); age < 0 || age > TTL {
		return Session{}, false
	}
	return s, true
}

// Path is the saved session's file inside the state directory.
func Path(stateDir string) string { return filepath.Join(stateDir, "session.json") }
