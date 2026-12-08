package music

import (
	"net/url"
	"strings"
)

const Deezer Service = "deezer"

// deezerDef keys "dz:<id>" and searches Deezer's keyless API.
var deezerDef = Def{
	ID: Deezer, Name: "Deezer", Saveable: true,
	Short: "dz", Hosts: []string{"deezer.com"},
	TrackID: func(_ *url.URL, seg []string) string {
		if id := after(seg, "track"); id != "" && strings.Trim(id, "0123456789") == "" {
			return id
		}
		return ""
	},
	Link:   prefixed("https://www.deezer.com/track/"),
	Search: &Catalog{URL: DeezerSearchURL, Parse: ParseDeezerSearch},
}
