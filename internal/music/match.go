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
	for _, s := range songs[:min(len(songs), considered)] {
		if s.VideoType != "MUSIC_VIDEO_TYPE_ATV" && s.VideoType != "MUSIC_VIDEO_TYPE_OMV" {
			continue
		}
		if Same(t, s.Title, s.Artists) {
			return s, true
		}
	}
	return Song{}, false
}

// Candidate is one search result of another service.
type Candidate struct {
	Title   string
	Artists []string
	URL     string
}

// Best is the first of the top results that Same accepts, by the same rules
// as Match; false when none is sure.
func Best(t Track, cands []Candidate) (Candidate, bool) {
	for _, c := range cands[:min(len(cands), considered)] {
		if c.URL != "" && Same(t, c.Title, c.Artists) {
			return c, true
		}
	}
	return Candidate{}, false
}

// Same reports whether a result titled title by credited is the track t:
// same title once folded and stripped of tails, the same version words, and
// the track's main artist among the result's or the result's main artist
// among the track's.
func Same(t Track, title string, credited []string) bool {
	want := fold(baseTitle(t.Title))
	credits := folded(artists(t.Artist))
	if want == "" || len(credits) == 0 {
		return false
	}
	if fold(baseTitle(title)) != want || version(title) != version(t.Title) {
		return false
	}
	var theirs []string
	for _, a := range credited {
		theirs = append(theirs, folded(artists(a))...)
	}
	return len(theirs) > 0 && (slices.Contains(theirs, credits[0]) || slices.Contains(credits, theirs[0]))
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
