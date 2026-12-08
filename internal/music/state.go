package music

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"sync"
	"time"

	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/store"
)

// Prefs is each user's saved service, in a file of its own, written
// atomically on every change.
type Prefs struct {
	path string
	mu   sync.Mutex
	m    map[snowflake.ID]Service
}

// OpenPrefs reads path; a missing file is an empty set.
func OpenPrefs(path string) (*Prefs, error) {
	p := &Prefs{path: path, m: map[snowflake.ID]Service{}}
	if err := readJSON(path, &p.m); err != nil {
		return nil, err
	}
	return p, nil
}

// Get is user's saved service.
func (p *Prefs) Get(user snowflake.ID) (Service, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.m[user]
	return s, ok
}

// Set saves user's service; only Searchable services can be saved.
func (p *Prefs) Set(user snowflake.ID, s Service) error {
	if !isSearchable(s) {
		return errors.New("music: not a service to save")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	old, had := p.m[user]
	p.m[user] = s
	if err := writeJSON(p.path, p.m); err != nil {
		if had {
			p.m[user] = old
		} else {
			delete(p.m, user)
		}
		return err
	}
	return nil
}

// Clear forgets user's service.
func (p *Prefs) Clear(user snowflake.ID) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	old, had := p.m[user]
	if !had {
		return nil
	}
	delete(p.m, user)
	if err := writeJSON(p.path, p.m); err != nil {
		p.m[user] = old
		return err
	}
	return nil
}

func isSearchable(s Service) bool {
	for _, x := range Searchable {
		if x == s {
			return true
		}
	}
	return false
}

// Contributed is a developer key and who gave it.
type Contributed struct {
	Key SpotifyKey
	By  snowflake.ID
	At  time.Time
}

// Keys holds contributed developer keys in a 0600 file of its own. Nothing
// in it is ever logged; its errors never hold a key.
type Keys struct {
	path    string
	mu      sync.Mutex
	spotify *Contributed
}

// keyFile is the on-disk form; SpotifyKey itself marshals as "[redacted]".
type keyFile struct {
	Spotify *struct {
		ClientID string       `json:"client_id"`
		Secret   string       `json:"client_secret"`
		By       snowflake.ID `json:"contributed_by"`
		At       time.Time    `json:"contributed_at"`
	} `json:"spotify,omitempty"`
}

// OpenKeys reads path; a missing file holds no keys.
func OpenKeys(path string) (*Keys, error) {
	var f keyFile
	if err := readJSON(path, &f); err != nil {
		return nil, errors.New("music: unreadable key file")
	}
	k := &Keys{path: path}
	if s := f.Spotify; s != nil && s.ClientID != "" && s.Secret != "" {
		k.spotify = &Contributed{Key: SpotifyKey{ClientID: s.ClientID, Secret: s.Secret}, By: s.By, At: s.At}
	}
	return k, nil
}

// Spotify is the contributed Spotify key, if any.
func (k *Keys) Spotify() (Contributed, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.spotify == nil {
		return Contributed{}, false
	}
	return *k.spotify, true
}

// SetSpotify stores c, replacing any key.
func (k *Keys) SetSpotify(c Contributed) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.write(&c); err != nil {
		return err
	}
	k.spotify = &c
	return nil
}

// RemoveSpotify drops the Spotify key.
func (k *Keys) RemoveSpotify() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.write(nil); err != nil {
		return err
	}
	k.spotify = nil
	return nil
}

func (k *Keys) write(c *Contributed) error {
	var f keyFile
	if c != nil {
		f.Spotify = &struct {
			ClientID string       `json:"client_id"`
			Secret   string       `json:"client_secret"`
			By       snowflake.ID `json:"contributed_by"`
			At       time.Time    `json:"contributed_at"`
		}{c.Key.ClientID, c.Key.Secret, c.By, c.At}
	}
	if err := writeJSON(k.path, f); err != nil {
		return errors.New("music: could not write the key file")
	}
	return os.Chmod(k.path, 0o600)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// writeJSON replaces path atomically; the temporary file is created 0600.
func writeJSON(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return store.WriteFile(path, b)
}
