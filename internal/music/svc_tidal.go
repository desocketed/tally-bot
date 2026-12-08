package music

import "net/url"

const Tidal Service = "tidal"

// tidalDef keys "td:<id>"; it is only ever the posted link's service.
var tidalDef = Def{
	ID: Tidal, Name: "Tidal",
	Short: "td", Hosts: []string{"tidal.com", "listen.tidal.com"},
	TrackID: func(_ *url.URL, seg []string) string { return after(seg, "track") },
	Link:    prefixed("https://tidal.com/track/"),
}
