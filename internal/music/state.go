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
	if !s.Searchable() {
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

// Contributed is a developer key and who gave it.
type Contributed struct {
	Key Secret
	By  snowflake.ID
	At  time.Time
}

// Keys holds contributed developer keys, one set per service, in a 0600
// file of its own. Nothing in it is ever logged; its errors never hold a
// key. Entries of services this build does not know are kept as they are.
type Keys struct {
	path  string
	mu    sync.Mutex
	known map[Service]Contributed
	other map[string]json.RawMessage
}

// The on-disk form of one service's key: its fields by KeyField.ID beside
// these two.
const (
	fieldBy = "contributed_by"
	fieldAt = "contributed_at"
)

// OpenKeys reads path; a missing file holds no keys.
func OpenKeys(path string) (*Keys, error) {
	var f map[string]json.RawMessage
	if err := readJSON(path, &f); err != nil {
		return nil, errors.New("music: unreadable key file")
	}
	k := &Keys{path: path, known: map[Service]Contributed{}, other: map[string]json.RawMessage{}}
	for name, raw := range f {
		d, ok := Lookup(Service(name))
		if !ok || d.Key == nil {
			k.other[name] = raw
			continue
		}
		var e map[string]json.RawMessage
		if json.Unmarshal(raw, &e) != nil {
			return nil, errors.New("music: unreadable key file")
		}
		sec := Secret{}
		for _, fd := range d.Key.Fields {
			var v string
			_ = json.Unmarshal(e[fd.ID], &v)
			sec[fd.ID] = v
		}
		sec, ok = d.Key.Complete(sec)
		if !ok {
			continue
		}
		c := Contributed{Key: sec}
		_ = json.Unmarshal(e[fieldBy], &c.By)
		_ = json.Unmarshal(e[fieldAt], &c.At)
		k.known[d.ID] = c
	}
	return k, nil
}

// Get is the key contributed for s, if any.
func (k *Keys) Get(s Service) (Contributed, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	c, ok := k.known[s]
	return c, ok
}

// Set stores c for s, replacing any key; c must be complete for s.
func (k *Keys) Set(s Service, c Contributed) error {
	d, ok := Lookup(s)
	if !ok || d.Key == nil {
		return errors.New("music: service takes no key")
	}
	if c.Key, ok = d.Key.Complete(c.Key); !ok {
		return errors.New("music: incomplete key")
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	old, had := k.known[s]
	k.known[s] = c
	if err := k.write(); err != nil {
		if had {
			k.known[s] = old
		} else {
			delete(k.known, s)
		}
		return err
	}
	return nil
}

// Remove drops the key of s.
func (k *Keys) Remove(s Service) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	old, had := k.known[s]
	if !had {
		return nil
	}
	delete(k.known, s)
	if err := k.write(); err != nil {
		k.known[s] = old
		return err
	}
	return nil
}

// write needs k.mu held.
func (k *Keys) write() error {
	f := map[string]any{}
	for name, raw := range k.other {
		f[name] = raw
	}
	for s, c := range k.known {
		e := map[string]any{fieldBy: c.By, fieldAt: c.At}
		for id, v := range c.Key { // the plain map: Secret marshals redacted
			e[id] = v
		}
		f[string(s)] = e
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
