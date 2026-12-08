package music

import "net/url"

const SoundCloud Service = "soundcloud"

// soundCloudDef keys "sc:<artist>/<track>"; it is only ever the posted
// link's service.
var soundCloudDef = Def{
	ID: SoundCloud, Name: "SoundCloud",
	Short: "sc", Hosts: []string{"soundcloud.com", "m.soundcloud.com"},
	TrackID: func(_ *url.URL, seg []string) string {
		if len(seg) == 2 {
			return seg[0] + "/" + seg[1]
		}
		return ""
	},
	Link: prefixed("https://soundcloud.com/"),
}
