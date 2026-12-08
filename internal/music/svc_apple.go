package music

import (
	"net/url"
	"strings"
)

const Apple Service = "apple"

// appleDef keys "am:<country>:<id>" and searches the keyless iTunes API.
var appleDef = Def{
	ID: Apple, Name: "Apple Music", Saveable: true,
	Short: "am", Hosts: []string{"music.apple.com"},
	TrackID: func(u *url.URL, seg []string) string {
		id := AppleTrackID(u)
		if id == "" {
			return ""
		}
		cc := "us"
		if len(seg) > 0 && len(seg[0]) == 2 {
			cc = strings.ToLower(seg[0])
		}
		return cc + ":" + id
	},
	Link: func(id string) (string, bool) {
		cc, id, ok := strings.Cut(id, ":")
		if !ok || len(cc) != 2 {
			return "", false
		}
		return "https://music.apple.com/" + cc + "/song/" + id, true
	},
	Search: &Catalog{URL: ITunesSearchURL, Parse: ParseITunesSearch},
}
