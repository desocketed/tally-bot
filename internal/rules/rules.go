// Package rules decides which module is on where. A rules file maps module and
// scope to a mode; the most specific scope wins, a thread inherits from its
// parent channel, and a scope with no rule has every module off.
package rules

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/disgoorg/snowflake/v2"
)

// Module names a feature the rules switch.
type Module string

const (
	PingGroups  Module = "ping-groups"
	Music       Module = "music"
	Hook        Module = "hook"
	Suggestions Module = "suggestions"
	// Chime lets the hook also raise alarms for unaddressed messages (Tally
	// named without a ping, an hourly sample). It acts only where Hook is on too.
	Chime Module = "chime"
)

// Modules lists every module, in the order the startup log shows them.
var Modules = []Module{PingGroups, Music, Hook, Suggestions, Chime}

// Panel lists the modules the settings panel offers: Discord allows five
// rows, one of them the scope, so Chime is set in the rules file only.
var Panel = Modules[:4]

// HasBeta reports whether m has a beta build path next to its stable one.
func (m Module) HasBeta() bool { return m == Music }

// Mode is what a rule sets for a module. Stable is the normal build ("on" in
// the file for every module but music, where it reads "stable").
type Mode uint8

const (
	Off Mode = iota
	Stable
	Beta
)

// On reports whether the module acts at all.
func (m Mode) On() bool { return m != Off }

// Name is the word the rules file uses for m on mod.
func (m Mode) Name(mod Module) string {
	switch {
	case m == Off:
		return "off"
	case m == Beta:
		return "beta"
	case mod.HasBeta():
		return "stable"
	}
	return "on"
}

// ParseMode reads the word of a rules file for mod.
func ParseMode(mod Module, s string) (Mode, error) {
	switch s {
	case "off":
		return Off, nil
	case "on":
		if !mod.HasBeta() {
			return Stable, nil
		}
	case "stable":
		if mod.HasBeta() {
			return Stable, nil
		}
	case "beta":
		if mod.HasBeta() {
			return Beta, nil
		}
	}
	want := `"on" or "off"`
	if mod.HasBeta() {
		want = `"stable", "beta" or "off"`
	}
	return Off, fmt.Errorf("%s: %q is not %s", mod, s, want)
}

// Place is where something happens: its server, its channel (or thread), and
// for a thread the channel it lives in (zero otherwise).
type Place struct {
	Guild, Channel, Parent snowflake.ID
}

type setting map[Module]Mode

// Rules is a parsed rules file. The zero value has every module off everywhere.
type Rules struct {
	servers  map[snowflake.ID]setting
	channels map[snowflake.ID]setting // channels and threads alike
}

type file struct {
	Server  map[string]map[string]string `toml:"server"`
	Channel map[string]map[string]string `toml:"channel"`
}

// Load reads the rules file at path. A missing file is an error: silence would
// switch everything off.
func Load(path string) (*Rules, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r, err := Parse(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return r, nil
}

// Parse reads rules in TOML: [server.<id>] and [channel.<id>] tables (a thread
// is a channel here) of module = mode.
func Parse(data []byte) (*Rules, error) {
	var f file
	md, err := toml.Decode(string(data), &f)
	if err != nil {
		return nil, err
	}
	if un := md.Undecoded(); len(un) > 0 {
		return nil, fmt.Errorf("unknown key %s", un[0])
	}
	r := &Rules{}
	if r.servers, err = scope("server", f.Server); err != nil {
		return nil, err
	}
	if r.channels, err = scope("channel", f.Channel); err != nil {
		return nil, err
	}
	return r, nil
}

func scope(kind string, in map[string]map[string]string) (map[snowflake.ID]setting, error) {
	out := map[snowflake.ID]setting{}
	for k, mods := range in {
		id, err := snowflake.Parse(k)
		if err != nil || id == 0 {
			return nil, fmt.Errorf("%s.%s: not an ID", kind, k)
		}
		s := setting{}
		for name, v := range mods {
			mod := Module(name)
			if !slices.Contains(Modules, mod) {
				return nil, fmt.Errorf("%s.%s: unknown module %q", kind, k, name)
			}
			if s[mod], err = ParseMode(mod, v); err != nil {
				return nil, fmt.Errorf("%s.%s: %w", kind, k, err)
			}
		}
		out[id] = s
	}
	return out, nil
}

// Mode resolves mod at p: a rule for the channel itself, else one for its
// parent channel, else one for the server, else Off.
func (r *Rules) Mode(mod Module, p Place) Mode {
	if r == nil {
		return Off
	}
	if m, ok := r.channels[p.Channel][mod]; ok {
		return m
	}
	if p.Parent != 0 {
		if m, ok := r.channels[p.Parent][mod]; ok {
			return m
		}
	}
	return r.servers[p.Guild][mod]
}

// Uses reports whether any rule turns mod on somewhere.
func (r *Rules) Uses(mod Module) bool {
	if r == nil {
		return false
	}
	for _, scopes := range []map[snowflake.ID]setting{r.servers, r.channels} {
		for _, s := range scopes {
			if s[mod].On() {
				return true
			}
		}
	}
	return false
}

// Describe lists what is set where, one line per scope, for the startup log.
func (r *Rules) Describe() []string {
	if r == nil {
		return nil
	}
	var out []string
	for _, k := range []struct {
		kind string
		set  map[snowflake.ID]setting
	}{{"server", r.servers}, {"channel", r.channels}} {
		ids := make([]snowflake.ID, 0, len(k.set))
		for id := range k.set {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		for _, id := range ids {
			var parts []string
			for _, mod := range Modules {
				if m, ok := k.set[id][mod]; ok {
					parts = append(parts, string(mod)+"="+m.Name(mod))
				}
			}
			out = append(out, fmt.Sprintf("%s %d: %s", k.kind, id, strings.Join(parts, " ")))
		}
	}
	return out
}
