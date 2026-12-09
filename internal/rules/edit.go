package rules

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/disgoorg/snowflake/v2"
)

// Kind is the table a rule lives in: a whole server, or a channel (a thread
// is a channel here).
type Kind uint8

const (
	Server Kind = iota
	Channel
)

func (k Kind) table() string {
	if k == Server {
		return "server"
	}
	return "channel"
}

// Own is the rule mod has in the scope itself, ignoring inheritance.
func (r *Rules) Own(k Kind, id snowflake.ID, mod Module) (Mode, bool) {
	if r == nil {
		return Off, false
	}
	m, ok := r.scopes(k)[id][mod]
	return m, ok
}

func (r *Rules) scopes(k Kind) map[snowflake.ID]setting {
	if k == Server {
		return r.servers
	}
	return r.channels
}

// With returns a copy of r with mod set to mode in the scope; set false
// removes the scope's own rule so it inherits again. r is not changed.
func (r *Rules) With(k Kind, id snowflake.ID, mod Module, mode Mode, set bool) *Rules {
	out := &Rules{servers: map[snowflake.ID]setting{}, channels: map[snowflake.ID]setting{}}
	if r != nil {
		for _, kind := range []Kind{Server, Channel} {
			dst := out.scopes(kind)
			for sid, s := range r.scopes(kind) {
				dst[sid] = maps.Clone(s)
			}
		}
	}
	dst := out.scopes(k)
	s := dst[id]
	if s == nil {
		s = setting{}
	}
	if set {
		s[mod] = mode
		dst[id] = s
	} else {
		delete(s, mod)
		if len(s) == 0 {
			delete(dst, id)
		}
	}
	return out
}

// Marshal writes r as a rules file: servers then channels by ID, modules in
// their fixed order, so a change shows as a small diff. Comments are not kept.
func (r *Rules) Marshal() []byte {
	if r == nil {
		return nil
	}
	var b bytes.Buffer
	for _, kind := range []Kind{Server, Channel} {
		set := r.scopes(kind)
		for _, id := range slices.Sorted(maps.Keys(set)) {
			if len(set[id]) == 0 {
				continue
			}
			if b.Len() > 0 {
				b.WriteByte('\n')
			}
			fmt.Fprintf(&b, "[%s.%d]\n", kind.table(), id)
			for _, mod := range Modules {
				if m, ok := set[id][mod]; ok {
					fmt.Fprintf(&b, "%s = %q\n", mod, m.Name(mod))
				}
			}
		}
	}
	return b.Bytes()
}

// Save writes r to path atomically: a temporary file in the same directory,
// synced, then renamed over path, so a reader sees the old or the new file,
// never half of one. An existing file's permissions are kept.
func (r *Rules) Save(path string) error {
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".rules-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // a no-op once renamed
	if _, err := f.Write(r.Marshal()); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(mode); err != nil {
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
