package music

import (
	"net/url"
	"slices"
	"strings"
)

// Service is a music service a link can point at; see services.
type Service string

// Searchable are the services a track is looked up on, in button order. Only
// these can be someone's saved service.
func Searchable() []Service {
	var out []Service
	for _, d := range services {
		if d.Saveable {
			out = append(out, d.ID)
		}
	}
	return out
}

// Searchable reports whether s is one of Searchable.
func (s Service) Searchable() bool {
	d, ok := Lookup(s)
	return ok && d.Saveable
}

// Valid reports whether s is a known service.
func (s Service) Valid() bool {
	_, ok := Lookup(s)
	return ok
}

// Name is the service's display name.
func (s Service) Name() string {
	if d, ok := Lookup(s); ok {
		return d.Name
	}
	return string(s)
}

// MaxKey bounds a track key so it fits a Discord custom_id with room to spare.
const MaxKey = 72

// Key is a short, stable name for the track a link found by Find points at:
// "<short>:<id>", see each service's TrackID ("sp:<id>", "am:<country>:<id>",
// "dz:<id>", "td:<id>", "sc:<artist>/<track>"). Empty for anything else or
// when too long.
func Key(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	seg := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	var k string
	for _, d := range services {
		if d.TrackID == nil || !slices.Contains(d.Hosts, host) {
			continue
		}
		if id := d.TrackID(u, seg); id != "" {
			k = d.Short + ":" + id
		}
		break
	}
	if len(k) > MaxKey || strings.ContainsAny(k, " ?#") {
		return ""
	}
	return k
}

// FromKey is the canonical link of a track key and the service it is on.
func FromKey(key string) (link string, s Service, ok bool) {
	short, rest, _ := strings.Cut(key, ":")
	if rest == "" {
		return "", "", false
	}
	i := slices.IndexFunc(services, func(d Def) bool { return d.Short != "" && d.Short == short })
	if i < 0 {
		return "", "", false
	}
	d := services[i]
	if link, ok = d.Link(rest); !ok || Key(link) != key {
		return "", "", false
	}
	return link, d.ID, true
}

// after is the path segment after name, empty if none.
func after(seg []string, name string) string {
	if i := slices.Index(seg, name); i >= 0 && i+1 < len(seg) {
		return seg[i+1]
	}
	return ""
}

// prefixed is a Link appending the id to base.
func prefixed(base string) func(string) (string, bool) {
	return func(id string) (string, bool) { return base + id, true }
}
