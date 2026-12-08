package music

import (
	"slices"
	"strings"
	"unicode"
)

// considered is how many top results Match looks at.
const considered = 3

// Match picks the song search result that is the track: among the top
// results, the first that
//   - is catalog audio or an official music video (the "Songs" shelf only
//     holds those: auto-generated Topic or official artist channels),
//   - has the same title once case, punctuation and a "(Remastered)",
//     "[Live]" or " - Radio Edit" tail are dropped, and is not a live, remix,
//     cover or other version the track is not, and
//   - credits the track's main artist (the first credited), or the track
//     credits the result's main artist.
//
// No match gives false: better no post than a wrong one.
func Match(t Track, songs []Song) (Song, bool) {
	title := fold(baseTitle(t.Title))
	credits := folded(artists(t.Artist))
	if title == "" || len(credits) == 0 {
		return Song{}, false
	}
	for _, s := range songs[:min(len(songs), considered)] {
		if s.VideoType != "MUSIC_VIDEO_TYPE_ATV" && s.VideoType != "MUSIC_VIDEO_TYPE_OMV" {
			continue
		}
		if fold(baseTitle(s.Title)) != title || version(s.Title) != version(t.Title) {
			continue
		}
		var theirs []string
		for _, a := range s.Artists {
			theirs = append(theirs, folded(artists(a))...)
		}
		if len(theirs) > 0 && (slices.Contains(theirs, credits[0]) || slices.Contains(credits, theirs[0])) {
			return s, true
		}
	}
	return Song{}, false
}

// versionWords mark a recording other than the original.
var versionWords = []string{"live", "remix", "acoustic", "cover", "karaoke", "instrumental", "sped up", "slowed", "demo", "edit", "mix", "version", "directo"}

// version is the set of version words in a title's tail, as one string.
func version(title string) string {
	tail := strings.ToLower(strings.TrimPrefix(title, baseTitle(title)))
	var found []string
	for _, w := range versionWords {
		if strings.Contains(tail, w) {
			found = append(found, w)
		}
	}
	return strings.Join(found, ",")
}

// baseTitle drops a "(Remastered 2009)", "[Live]" or " - Radio Edit" tail.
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

func folded(names []string) []string {
	var out []string
	for _, n := range names {
		if f := fold(n); f != "" {
			out = append(out, f)
		}
	}
	return out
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
