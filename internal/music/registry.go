package music

import (
	"net/url"
	"slices"
)

// Def is one music service: everything the bot needs to know of it. Each
// service has a file of its own (svc_*.go) and an entry in services.
type Def struct {
	ID   Service
	Name string
	// Saveable services are looked up for every track, get a button on the
	// reply, and can be someone's saved service; in services order.
	Saveable bool

	// Short prefixes the service's track keys ("sp" for "sp:<id>"); empty
	// when its links have no track key.
	Short string
	// Hosts are the link hosts TrackID reads, without "www.".
	Hosts []string
	// TrackID is the part of a track key after Short, from a link's URL and
	// path segments; empty when the link is not a track.
	TrackID func(u *url.URL, seg []string) string
	// Link is the canonical link of a track key's TrackID part.
	Link func(id string) (string, bool)

	// Search looks a track up by title and artist without a key. Nil when
	// the service has no keyless search.
	Search *Catalog
	// Key is set when looking the service up takes a contributed developer
	// key; nil for keyless services.
	Key *KeySpec
}

// Catalog is a keyless search by title and artist: the request URL and a
// parser of its answer.
type Catalog struct {
	URL   func(Track) string
	Parse func([]byte) ([]Candidate, error)
}

// services is every known service, in button order. Adding a service is a
// new svc_*.go file and one entry here.
var services = []Def{
	youTubeMusicDef,
	appleDef,
	deezerDef,
	spotifyDef,
	tidalDef,
	soundCloudDef,
}

// Lookup is the definition of s.
func Lookup(s Service) (Def, bool) {
	i := slices.IndexFunc(services, func(d Def) bool { return d.ID == s })
	if i < 0 {
		return Def{}, false
	}
	return services[i], true
}

// Services is every known service, in button order.
func Services() []Def { return slices.Clone(services) }
