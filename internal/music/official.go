package music

import (
	"encoding/json"
	"strings"
	"unicode"
)

// Video is the YouTube video found for a track.
type Video struct {
	URL     string
	Title   string
	Channel string
}

type entity struct {
	Type       string `json:"type"`
	Title      string `json:"title"`
	ArtistName string `json:"artistName"` // for a YouTube entity: the channel's name
}

type response struct {
	EntityUniqueID  string `json:"entityUniqueId"`
	LinksByPlatform map[string]struct {
		URL            string `json:"url"`
		EntityUniqueID string `json:"entityUniqueId"`
	} `json:"linksByPlatform"`
	EntitiesByUniqueID map[string]entity `json:"entitiesByUniqueId"`
}

// Official reads an Odesli links response and returns the track's YouTube
// video only when it is confidently the official one. It needs Odesli's
// catalog entry for the video (title and channel) and the source track's
// artist and title, then accepts the video when
//   - its channel is one of the track's artists: "<artist> - Topic" (the
//     auto-generated channel), "<artist>VEVO", or "<artist>" with an
//     optional Official, Music or TV after it, and
//   - its title contains the track's title without a bracketed or dashed tail.
//
// Anything else, a fan upload included, gives false: better no post than a
// wrong one.
func Official(body []byte) (Video, bool, error) {
	var r response
	if err := json.Unmarshal(body, &r); err != nil {
		return Video{}, false, err
	}
	src, ok := r.EntitiesByUniqueID[r.EntityUniqueID]
	if !ok || src.Title == "" || src.ArtistName == "" {
		return Video{}, false, nil
	}
	for _, p := range []string{"youtube", "youtubeMusic"} {
		l, ok := r.LinksByPlatform[p]
		if !ok || l.URL == "" {
			continue
		}
		yt, ok := r.EntitiesByUniqueID[l.EntityUniqueID]
		if !ok {
			continue
		}
		v := Video{URL: l.URL, Title: yt.Title, Channel: yt.ArtistName}
		return v, trusted(v, src), nil
	}
	return Video{}, false, nil
}

func trusted(v Video, src entity) bool {
	title := fold(baseTitle(src.Title))
	if title == "" || !strings.Contains(fold(v.Title), title) {
		return false
	}
	name := fold(strings.TrimSuffix(strings.TrimSpace(v.Channel), " - Topic"))
	for _, w := range []string{"vevo", "official", "music", "tv"} {
		name = strings.TrimSuffix(name, w)
	}
	for _, a := range artists(src.ArtistName) {
		if name != "" && name == fold(a) {
			return true
		}
	}
	return false
}

// baseTitle drops a "(Remastered 2009)", "[Live]" or " - Radio Edit" tail,
// which video titles often leave out.
func baseTitle(t string) string {
	for _, sep := range []string{" (", " [", " - "} {
		if i := strings.Index(t, sep); i > 0 {
			t = t[:i]
		}
	}
	return t
}

// artists splits a credit like "A, B & C feat. D" into names.
func artists(credit string) []string {
	r := strings.NewReplacer(" & ", ",", " feat. ", ",", " ft. ", ",", " featuring ", ",", " x ", ",", " and ", ",")
	return strings.Split(r.Replace(credit), ",")
}

// fold keeps only lower-cased letters and digits, so "Rick Astley" and
// "RickAstley" match.
func fold(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}
