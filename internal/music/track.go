package music

import (
	"encoding/json"
	"errors"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Track is what a link points at, read from the service without a key.
type Track struct {
	Title  string
	Artist string // as credited, possibly several: "A, B & C"
}

// ErrNoTrack is a page or answer that does not name a track.
var ErrNoTrack = errors.New("music: no track title and artist")

// source says where to read a link's track and how to parse the answer.
type source struct {
	url   string
	parse func([]byte) (Track, error)
}

// sourceFor maps a link found by Find to its keyless metadata source:
//   - Spotify: the page's meta tags (served to non-browser agents)
//   - Apple Music: the iTunes Lookup API
//   - Tidal: the page's meta tags
//   - Deezer: its public API
//   - SoundCloud: its oEmbed endpoint
func sourceFor(link string) (source, bool) {
	u, err := url.Parse(link)
	if err != nil {
		return source{}, false
	}
	seg := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
	after := func(name string) string {
		if i := slices.Index(seg, name); i >= 0 && i+1 < len(seg) {
			return seg[i+1]
		}
		return ""
	}
	switch strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") {
	case "open.spotify.com":
		if id := after("track"); id != "" {
			return source{"https://open.spotify.com/track/" + url.PathEscape(id), ParseSpotify}, true
		}
	case "music.apple.com":
		if id := AppleTrackID(u); id != "" {
			q := url.Values{"id": {id}}
			if len(seg) > 0 && len(seg[0]) == 2 {
				q.Set("country", seg[0])
			}
			return source{"https://itunes.apple.com/lookup?" + q.Encode(), ParseITunes}, true
		}
	case "tidal.com", "listen.tidal.com":
		if id := after("track"); id != "" {
			return source{"https://tidal.com/track/" + url.PathEscape(id), ParseTidal}, true
		}
	case "deezer.com":
		if id := after("track"); id != "" && strings.Trim(id, "0123456789") == "" {
			return source{"https://api.deezer.com/track/" + id, ParseDeezer}, true
		}
	case "soundcloud.com", "m.soundcloud.com":
		page := "https://soundcloud.com" + u.EscapedPath()
		return source{"https://soundcloud.com/oembed?" + url.Values{"format": {"json"}, "url": {page}}.Encode(), ParseSoundCloud}, true
	}
	return source{}, false
}

var (
	metaTag  = regexp.MustCompile(`(?is)<meta\s[^>]*>`)
	metaAttr = regexp.MustCompile(`(?is)([a-z:_-]+)\s*=\s*"([^"]*)"`)
)

// meta returns a page's meta tags, property or name to content; the first
// tag of a key wins.
func meta(page []byte) map[string]string {
	out := map[string]string{}
	for _, tag := range metaTag.FindAll(page, -1) {
		var key, content string
		for _, a := range metaAttr.FindAllSubmatch(tag, -1) {
			switch strings.ToLower(string(a[1])) {
			case "property", "name":
				key = string(a[2])
			case "content":
				content = html.UnescapeString(string(a[2]))
			}
		}
		if _, seen := out[key]; key != "" && !seen {
			out[key] = strings.TrimSpace(content)
		}
	}
	return out
}

func track(title, artist string) (Track, error) {
	t := Track{Title: strings.TrimSpace(title), Artist: strings.TrimSpace(artist)}
	if t.Title == "" || t.Artist == "" {
		return Track{}, ErrNoTrack
	}
	return t, nil
}

// ParseSpotify reads a track page: og:title, and the artists from
// music:musician_description or else the first part of og:description.
func ParseSpotify(page []byte) (Track, error) {
	m := meta(page)
	if m["og:type"] != "music.song" {
		return Track{}, ErrNoTrack
	}
	artist := m["music:musician_description"]
	if artist == "" {
		artist, _, _ = strings.Cut(m["og:description"], " · ")
	}
	return track(m["og:title"], artist)
}

// ParseTidal reads a track page: og:title is "<artist> - <title>" and
// og:description "Listen to <title> on TIDAL", which settles where the
// artist ends even when the title has a dash.
func ParseTidal(page []byte) (Track, error) {
	m := meta(page)
	title, ok := strings.CutPrefix(m["og:description"], "Listen to ")
	title, ok2 := strings.CutSuffix(title, " on TIDAL")
	artist, ok3 := strings.CutSuffix(m["og:title"], " - "+title)
	if !ok || !ok2 || !ok3 {
		return Track{}, ErrNoTrack
	}
	return track(title, artist)
}

// ParseITunes reads an iTunes Lookup answer for one song.
func ParseITunes(b []byte) (Track, error) {
	var r struct {
		Results []struct {
			Kind       string `json:"kind"`
			TrackName  string `json:"trackName"`
			ArtistName string `json:"artistName"`
		} `json:"results"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return Track{}, err
	}
	for _, s := range r.Results {
		if s.Kind == "song" {
			return track(s.TrackName, s.ArtistName)
		}
	}
	return Track{}, ErrNoTrack
}

// ParseDeezer reads a Deezer API track; an unknown id answers 200 with an
// error object, which gives ErrNoTrack.
func ParseDeezer(b []byte) (Track, error) {
	var r struct {
		Title        string `json:"title"`
		Contributors []struct {
			Name string `json:"name"`
		} `json:"contributors"`
		Artist struct {
			Name string `json:"name"`
		} `json:"artist"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return Track{}, err
	}
	var names []string
	for _, c := range r.Contributors {
		if c.Name != "" && !slices.Contains(names, c.Name) {
			names = append(names, c.Name)
		}
	}
	if len(names) == 0 {
		names = []string{r.Artist.Name}
	}
	return track(r.Title, strings.Join(names, ", "))
}

// ParseSoundCloud reads an oEmbed answer: title is "<title> by <author>".
func ParseSoundCloud(b []byte) (Track, error) {
	var r struct {
		Title  string `json:"title"`
		Author string `json:"author_name"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return Track{}, err
	}
	title, ok := strings.CutSuffix(r.Title, " by "+r.Author)
	if !ok {
		return Track{}, ErrNoTrack
	}
	return track(title, r.Author)
}
