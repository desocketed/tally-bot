package music

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestParseSearchFixture(t *testing.T) {
	b, err := os.ReadFile("testdata/ytm_search.json")
	if err != nil {
		t.Fatal(err)
	}
	songs, err := ParseSearch(b)
	if err != nil {
		t.Fatal(err)
	}
	if len(songs) != 3 {
		t.Fatalf("%d songs, want 3", len(songs))
	}
	want := Song{VideoID: "lYBUbBu4W08", Title: "Never Gonna Give You Up", Artists: []string{"Rick Astley"},
		Album: "Whenever You Need Somebody", VideoType: "MUSIC_VIDEO_TYPE_ATV"}
	got := songs[0]
	if got.VideoID != want.VideoID || got.Title != want.Title || !slices.Equal(got.Artists, want.Artists) ||
		got.Album != want.Album || got.VideoType != want.VideoType {
		t.Errorf("first = %+v, want %+v", got, want)
	}
	if a := songs[1].Artists; !slices.Equal(a, []string{"Ivan Papetti"}) {
		t.Errorf("an artist without a link is still read: %v", a)
	}

	// The fixture's top song is the Spotify fixture's track.
	if s, ok := Match(Track{"Never Gonna Give You Up", "Rick Astley"}, songs); !ok || s.VideoID != "lYBUbBu4W08" {
		t.Errorf("Match = %+v %v", s, ok)
	}
}

// Results outside the "Songs" shelf are never trusted.
func TestParseSearchOtherShelf(t *testing.T) {
	b, err := os.ReadFile("testdata/ytm_search.json")
	if err != nil {
		t.Fatal(err)
	}
	videos := strings.Replace(string(b), `"text":"Songs"`, `"text":"Videos"`, 1)
	songs, err := ParseSearch([]byte(videos))
	if err != nil || len(songs) != 0 {
		t.Errorf("got %d songs from a Videos shelf (%v)", len(songs), err)
	}
}

func TestMatch(t *testing.T) {
	atv := func(title string, artists ...string) Song {
		return Song{VideoID: "v", Title: title, Artists: artists, VideoType: "MUSIC_VIDEO_TYPE_ATV"}
	}
	for _, tc := range []struct {
		name  string
		track Track
		songs []Song
		ok    bool
	}{
		{"exact", Track{"Hello", "Adele"}, []Song{atv("Hello", "Adele")}, true},
		{"case and punctuation", Track{"bad guy", "Billie Eilish"}, []Song{atv("Bad Guy!", "Billie Eilish")}, true},
		{"remaster tail", Track{"Song - Remastered 2011", "Band"}, []Song{atv("Song", "Band")}, true},
		{"featured artist on their side", Track{"Song", "A"}, []Song{atv("Song (feat. B)", "A", "B")}, true},
		{"featured artist on our side", Track{"Song", "A, B"}, []Song{atv("Song", "A & B")}, true},
		{"our main artist is their guest", Track{"Song", "B"}, []Song{atv("Song", "A", "B")}, true},
		{"official video", Track{"Hello", "Adele"}, []Song{{VideoID: "v", Title: "Hello", Artists: []string{"Adele"}, VideoType: "MUSIC_VIDEO_TYPE_OMV"}}, true},
		{"second result", Track{"Hello", "Adele"}, []Song{atv("Hello", "Lionel Richie"), atv("Hello", "Adele")}, true},
		{"beyond the top three", Track{"Hello", "Adele"}, []Song{atv("Hello", "X"), atv("Hello", "Y"), atv("Hello", "Z"), atv("Hello", "Adele")}, false},
		{"other artist", Track{"Hello", "Adele"}, []Song{atv("Hello", "Lionel Richie")}, false},
		{"other title", Track{"Hello", "Adele"}, []Song{atv("Hello Again", "Adele")}, false},
		{"live version", Track{"Hello", "Adele"}, []Song{atv("Hello (Live at the BBC)", "Adele")}, false},
		{"remix", Track{"Hello", "Adele"}, []Song{atv("Hello - Remix", "Adele")}, false},
		{"both live", Track{"Hello - Live", "Adele"}, []Song{atv("Hello (Live)", "Adele")}, true},
		{"user upload", Track{"Hello", "Adele"}, []Song{{VideoID: "v", Title: "Hello", Artists: []string{"Adele"}, VideoType: "MUSIC_VIDEO_TYPE_UGC"}}, false},
		{"no results", Track{"Hello", "Adele"}, nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, ok := Match(tc.track, tc.songs); ok != tc.ok {
				t.Errorf("ok = %v, want %v", ok, tc.ok)
			}
		})
	}
}
