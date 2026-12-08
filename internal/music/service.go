package music

import (
	"net/url"
	"slices"
	"strings"
)

// Service is a music service a link can point at.
type Service string

const (
	Spotify      Service = "spotify"
	Apple        Service = "apple"
	YouTubeMusic Service = "youtube_music"
	Tidal        Service = "tidal"
	Deezer       Service = "deezer"
	SoundCloud   Service = "soundcloud"
)

// Searchable are the services a track is looked up on, in button order. Only
// these can be someone's saved service.
var Searchable = []Service{YouTubeMusic, Apple, Deezer, Spotify}

// Searchable reports whether s is one of Searchable.
func (s Service) Searchable() bool { return slices.Contains(Searchable, s) }

// Valid reports whether s is a known service.
func (s Service) Valid() bool {
	return slices.Contains([]Service{Spotify, Apple, YouTubeMusic, Tidal, Deezer, SoundCloud}, s)
}

// Name is the service's display name.
func (s Service) Name() string {
	switch s {
	case Spotify:
		return "Spotify"
	case Apple:
		return "Apple Music"
	case YouTubeMusic:
		return "YouTube Music"
	case Tidal:
		return "Tidal"
	case Deezer:
		return "Deezer"
	case SoundCloud:
		return "SoundCloud"
	}
	return string(s)
}

// NeedsKey reports whether looking s up takes a contributed developer key.
func (s Service) NeedsKey() bool { return s == Spotify }

// MaxKey bounds a track key so it fits a Discord custom_id with room to spare.
const MaxKey = 72

// Key is a short, stable name for the track a link found by Find points at:
// "sp:<id>", "am:<country>:<id>", "dz:<id>", "td:<id>" or "sc:<artist>/<track>".
// Empty for anything else or when too long.
func Key(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	seg := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	after := func(name string) string {
		if i := slices.Index(seg, name); i >= 0 && i+1 < len(seg) {
			return seg[i+1]
		}
		return ""
	}
	var k string
	switch strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") {
	case "open.spotify.com":
		if id := after("track"); id != "" {
			k = "sp:" + id
		}
	case "music.apple.com":
		if id := AppleTrackID(u); id != "" {
			cc := "us"
			if len(seg) > 0 && len(seg[0]) == 2 {
				cc = strings.ToLower(seg[0])
			}
			k = "am:" + cc + ":" + id
		}
	case "deezer.com":
		if id := after("track"); id != "" && strings.Trim(id, "0123456789") == "" {
			k = "dz:" + id
		}
	case "tidal.com", "listen.tidal.com":
		if id := after("track"); id != "" {
			k = "td:" + id
		}
	case "soundcloud.com", "m.soundcloud.com":
		if len(seg) == 2 {
			k = "sc:" + seg[0] + "/" + seg[1]
		}
	}
	if len(k) > MaxKey || strings.ContainsAny(k, " ?#") {
		return ""
	}
	return k
}

// FromKey is the canonical link of a track key and the service it is on.
func FromKey(key string) (link string, s Service, ok bool) {
	kind, rest, _ := strings.Cut(key, ":")
	if rest == "" {
		return "", "", false
	}
	switch kind {
	case "sp":
		link, s = "https://open.spotify.com/track/"+rest, Spotify
	case "am":
		cc, id, ok := strings.Cut(rest, ":")
		if !ok || len(cc) != 2 {
			return "", "", false
		}
		link, s = "https://music.apple.com/"+cc+"/song/"+id, Apple
	case "dz":
		link, s = "https://www.deezer.com/track/"+rest, Deezer
	case "td":
		link, s = "https://tidal.com/track/"+rest, Tidal
	case "sc":
		link, s = "https://soundcloud.com/"+rest, SoundCloud
	default:
		return "", "", false
	}
	if Key(link) != key {
		return "", "", false
	}
	return link, s, true
}

// YouTubeMusicURL is a video's YouTube Music link.
func YouTubeMusicURL(videoID string) string { return "https://music.youtube.com/watch?v=" + videoID }
