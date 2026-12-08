// Package store persists groups and every role the bot created, as one JSON
// file replaced atomically on each change. It is not safe for concurrent use.
package store

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"time"

	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/group"
)

type state struct {
	Groups   map[string]group.Group `json:"groups"`
	Roles    map[string]Role        `json:"roles"`
	Attempts map[string]Attempt     `json:"attempts,omitempty"`
}

// AttemptTTL is how long a failed create modal stays fixable.
const AttemptTTL = 10 * time.Minute

// Attempt is a user's last create modal values, kept so a failed submit can
// be reopened pre-filled. Duration, Custom and Slots are the raw field values.
type Attempt struct {
	At       time.Time `json:"at"`
	Name     string    `json:"name"`
	Desc     string    `json:"desc"`
	Duration string    `json:"duration"`
	Custom   string    `json:"custom"`
	Slots    string    `json:"slots"`
}

// PutAttempt records user's last attempt and drops every expired one.
func (st *Store) PutAttempt(user snowflake.ID, a Attempt) error {
	if st.s.Attempts == nil {
		st.s.Attempts = map[string]Attempt{}
	}
	for k, old := range st.s.Attempts {
		if a.At.Sub(old.At) > AttemptTTL {
			delete(st.s.Attempts, k)
		}
	}
	st.s.Attempts[key(user)] = a
	return st.save()
}

// Attempt returns user's last attempt if it is no older than AttemptTTL at now.
func (st *Store) Attempt(user snowflake.ID, now time.Time) (Attempt, bool) {
	a, ok := st.s.Attempts[key(user)]
	return a, ok && now.Sub(a.At) <= AttemptTTL
}

// Role is a role the bot created: its guild and when its group ends. Expires
// is zero only for roles stored before it was recorded.
type Role struct {
	Guild   snowflake.ID `json:"guild"`
	Expires time.Time    `json:"expires,omitzero"`
}

// UnmarshalJSON also reads the old form, a bare guild id.
func (r *Role) UnmarshalJSON(b []byte) error {
	var guild snowflake.ID
	if err := json.Unmarshal(b, &guild); err == nil {
		*r = Role{Guild: guild}
		return nil
	}
	type plain Role
	return json.Unmarshal(b, (*plain)(r))
}

type Store struct {
	path string
	s    state
}

// Open loads path; a missing file is an empty store.
func Open(path string) (*Store, error) {
	st := &Store{path: path, s: state{Groups: map[string]group.Group{}, Roles: map[string]Role{}}}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &st.s); err != nil {
		return nil, err
	}
	return st, nil
}

func key(id snowflake.ID) string { return strconv.FormatUint(uint64(id), 10) }

// Groups returns all groups sorted by end time.
func (st *Store) Groups() []group.Group {
	gs := slices.Collect(maps.Values(st.s.Groups))
	slices.SortFunc(gs, func(a, b group.Group) int { return a.EndsAt.Compare(b.EndsAt) })
	return gs
}

func (st *Store) Group(role snowflake.ID) (group.Group, bool) {
	g, ok := st.s.Groups[key(role)]
	return g, ok
}

// Roles returns every stored role by id.
func (st *Store) Roles() map[snowflake.ID]Role {
	out := make(map[snowflake.ID]Role, len(st.s.Roles))
	for r, g := range st.s.Roles {
		id, _ := snowflake.Parse(r)
		out[id] = g
	}
	return out
}

func (st *Store) PutGroup(g group.Group) error {
	st.s.Groups[key(g.Role)] = g
	return st.save()
}

// AddRole records a role the bot created, before anything else can fail.
func (st *Store) AddRole(guild, role snowflake.ID, expires time.Time) error {
	st.s.Roles[key(role)] = Role{Guild: guild, Expires: expires}
	return st.save()
}

// DropGroup drops a group but keeps its role for the orphan sweep.
func (st *Store) DropGroup(role snowflake.ID) error {
	delete(st.s.Groups, key(role))
	return st.save()
}

// Forget drops a role and its group.
func (st *Store) Forget(role snowflake.ID) error {
	delete(st.s.Groups, key(role))
	delete(st.s.Roles, key(role))
	return st.save()
}

func (st *Store) save() error {
	b, err := json.MarshalIndent(st.s, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(st.path, b)
}

// WriteFile replaces path with b atomically: a synced temporary file in the
// same directory, renamed over it.
func WriteFile(path string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(b); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
