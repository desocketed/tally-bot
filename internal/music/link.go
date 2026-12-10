// Package music finds music links in chat and looks up the official YouTube
// video of the same track through YouTube Music's search, without API keys.
package music

import (
	"log/slog"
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
	for _, raw := range urls(text) {
		l, ok, _ := classify(raw, youTube)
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

// urls is each whitespace-separated word of text that holds an http(s) URL,
// from the scheme on, without trailing markdown or punctuation.
func urls(text string) []string {
	var out []string
	for _, w := range strings.Fields(text) {
		i := strings.Index(w, "https://")
		if j := strings.Index(w, "http://"); j >= 0 && (i < 0 || j < i) {
			i = j
		}
		if i >= 0 {
			out = append(out, strings.TrimRight(w[i:], ">)]}.,!?;:'\"*_~|"))
		}
	}
	return out
}

// Reason says why a link got no reply.
type Reason string

const (
	UnknownHost Reason = "unrecognised-host" // not a music service the bot reads
	NotATrack   Reason = "not-a-track"       // a music service's album, playlist, artist or other page
	NoMatch     Reason = "no-match"          // a track with no confident match to reply with
)

// Skipped is a link the bot passed over: its host and path shape, cut down
// to harmless characters, never its ids or query.
type Skipped struct {
	Host, Shape string
	Reason      Reason
}

// FirstSkipped is the first URL in text that Find (or FindWithYouTube)
// passes over, and why; false when there is none. A link of an unrecognised
// host for which notMusic (may be nil) says true is not counted.
func FirstSkipped(text string, youTube bool, notMusic func(host string) bool) (Skipped, bool) {
	for _, raw := range urls(text) {
		if _, ok, known := classify(raw, youTube); !ok {
			if known {
				return Skip(raw, NotATrack), true
			}
			s := Skip(raw, UnknownHost)
			if notMusic != nil && notMusic(s.Host) {
				slog.Debug("music: link host listed as not music", "host", s.Host, "shape", s.Shape)
				continue
			}
			return s, true
		}
	}
	return Skipped{}, false
}

// Skip describes link as passed over for r.
func Skip(link string, r Reason) Skipped {
	s := Skipped{Host: "?", Shape: "?", Reason: r}
	u, err := url.Parse(link)
	if err != nil {
		return s
	}
	if h := keep(strings.ToLower(u.Hostname()), "abcdefghijklmnopqrstuvwxyz0123456789.-", 63); h != "" {
		s.Host = h
	}
	seg := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	s.Shape = "/"
	if len(seg) > 0 {
		first := seg[0]
		if len(first) > 20 || keep(first, "abcdefghijklmnopqrstuvwxyz-", 20) != first {
			first = "*"
		}
		s.Shape += first
		if len(seg) > 1 {
			s.Shape += "/*"
		}
	}
	return s
}

// keep is s when it holds only allowed characters and is at most n long,
// else the empty string.
func keep(s, allowed string, n int) string {
	if len(s) > n || strings.Trim(s, allowed) != "" {
		return ""
	}
	return s
}

// classify is raw's canonical form and whether it is a track link to look
// up; known says its host is a music service the bot reads.
func classify(raw string, youTube bool) (link string, ok, known bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Port() != "" {
		return "", false, false
	}
	seg := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	has := func(names ...string) bool {
		return slices.ContainsFunc(seg, func(s string) bool { return slices.Contains(names, s) })
	}
	known = true
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	switch host {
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
		known = youTube && slices.Contains(youTubeHosts, host)
	}
	return u.String(), ok, known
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
