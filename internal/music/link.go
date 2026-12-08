// Package music finds music links in chat and looks up the official YouTube
// video of the same track through YouTube Music's search, without API keys.
package music

import (
	"net/url"
	"slices"
	"strings"
)

// MaxLinks caps how many links of one message are looked up.
const MaxLinks = 3

// Find returns the Spotify, Apple Music, Tidal, Deezer and SoundCloud track
// links in text (albums and playlists are skipped), in order, without duplicates and at most MaxLinks.
// YouTube links are never returned. Each whitespace-separated word is parsed
// as a URL on its own; markdown and angle brackets around it are ignored.
func Find(text string) []string { return find(text, false) }

// FindWithYouTube is Find that also returns YouTube and YouTube Music watch
// links (see YouTubeVideoID); whether the video is a music track is only
// known once it is looked up.
func FindWithYouTube(text string) []string { return find(text, true) }

func find(text string, youTube bool) []string {
	var out []string
	for _, w := range strings.Fields(text) {
		i := strings.Index(w, "https://")
		if j := strings.Index(w, "http://"); j >= 0 && (i < 0 || j < i) {
			i = j
		}
		if i < 0 {
			continue
		}
		l, ok := classify(strings.TrimRight(w[i:], ">)]}.,!?;:'\"*_~|"), youTube)
		if !ok || slices.Contains(out, l) {
			continue
		}
		out = append(out, l)
		if len(out) == MaxLinks {
			break
		}
	}
	return out
}

func classify(raw string, youTube bool) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Port() != "" {
		return "", false
	}
	seg := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	has := func(names ...string) bool {
		return slices.ContainsFunc(seg, func(s string) bool { return slices.Contains(names, s) })
	}
	var ok bool
	switch strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") {
	case "open.spotify.com":
		if len(seg) > 0 && strings.HasPrefix(seg[0], "intl-") {
			seg = seg[1:]
		}
		ok = len(seg) >= 2 && seg[0] == "track"
	case "music.apple.com":
		ok = AppleTrackID(u) != ""
	case "tidal.com", "listen.tidal.com", "deezer.com":
		ok = has("track")
	case "soundcloud.com", "m.soundcloud.com":
		ok = len(seg) == 2 && !slices.Contains(soundcloudReserved, seg[0])
	default:
		ok = youTube && YouTubeVideoID(u) != ""
	}
	return u.String(), ok
}

// AppleTrackID is the song id of an Apple Music song link: the ?i= of an
// album link, or the last part of a /song/ link. Empty for anything else.
func AppleTrackID(u *url.URL) string {
	seg := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	id := u.Query().Get("i")
	if slices.Contains(seg, "song") && len(seg) > 0 {
		id = seg[len(seg)-1]
	} else if !slices.Contains(seg, "album") {
		return ""
	}
	if id == "" || strings.Trim(id, "0123456789") != "" {
		return ""
	}
	return id
}

// soundcloudReserved are first path segments that are pages, not artists.
var soundcloudReserved = []string{"discover", "search", "you", "stream", "upload", "settings", "pages", "charts", "terms-of-use", "messages", "notifications", "people"}
