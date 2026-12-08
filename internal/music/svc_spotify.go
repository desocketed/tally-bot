package music

import "net/url"

const Spotify Service = "spotify"

// spotifyDef keys "sp:<id>"; looking it up takes a contributed key.
var spotifyDef = Def{
	ID: Spotify, Name: "Spotify", Saveable: true,
	Short: "sp", Hosts: []string{"open.spotify.com"},
	TrackID: func(_ *url.URL, seg []string) string { return after(seg, "track") },
	Link:    prefixed("https://open.spotify.com/track/"),
}
