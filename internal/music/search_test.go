package music

import (
	"strings"
	"testing"
)

var rick = Track{Title: "Never Gonna Give You Up", Artist: "Rick Astley"}

func TestITunesSearchPicksTheSong(t *testing.T) {
	cands, err := ParseITunesSearch(fixture(t, "itunes_search.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 3 {
		t.Fatalf("music videos must be skipped: %+v", cands)
	}
	c, ok := Best(rick, cands)
	if !ok || c.URL != "https://music.apple.com/us/album/never-gonna-give-you-up/1559885420?i=1559885421" {
		t.Errorf("got %+v %v (the Cake Mix is another version)", c, ok)
	}
	if !strings.Contains(ITunesSearchURL(rick), "term=Rick+Astley+Never+Gonna+Give+You+Up") {
		t.Error(ITunesSearchURL(rick))
	}
}

func TestDeezerSearch(t *testing.T) {
	cands, err := ParseDeezerSearch(fixture(t, "deezer_search.json"))
	if err != nil {
		t.Fatal(err)
	}
	if c, ok := Best(rick, cands); !ok || c.URL != "https://www.deezer.com/track/3786363472" {
		t.Errorf("got %+v %v", c, ok)
	}
}

// Deezer's fielded search misses tracks like this one that its plain search
// finds first, so the query is the plain one.
func TestDeezerSearchPlainQuery(t *testing.T) {
	park := Track{Title: "daydrinking @ the park", Artist: "takumi"}
	if u := DeezerSearchURL(park); !strings.Contains(u, "q=takumi+daydrinking+%40+the+park") {
		t.Error(u)
	}
	cands := []Candidate{
		{Title: "daydrinking @ the park", Artists: []string{"TAKUMI"}, URL: "https://www.deezer.com/track/1"},
		{Title: "daydrinking @ the park (Instrumental)", Artists: []string{"TAKUMI"}, URL: "https://www.deezer.com/track/2"},
	}
	if c, ok := Best(park, cands); !ok || c.URL != "https://www.deezer.com/track/1" {
		t.Errorf("got %+v %v", c, ok)
	}
}

func TestBestStrict(t *testing.T) {
	cases := []struct {
		name  string
		track Track
		cands []Candidate
		ok    bool
	}{
		{"remaster tail is the same track", rick,
			[]Candidate{{"Never Gonna Give You Up (Remastered 2022)", []string{"Rick Astley"}, "u"}}, true},
		{"case and punctuation", Track{"Don't Stop Me Now", "Queen"},
			[]Candidate{{"DONT STOP ME NOW", []string{"QUEEN"}, "u"}}, true},
		{"live is another version", rick,
			[]Candidate{{"Never Gonna Give You Up (Live)", []string{"Rick Astley"}, "u"}}, false},
		{"another artist's cover", rick,
			[]Candidate{{"Never Gonna Give You Up", []string{"Some Tribute Band"}, "u"}}, false},
		{"featured artist credits the main one", Track{"Get Lucky", "Daft Punk, Pharrell Williams"},
			[]Candidate{{"Get Lucky", []string{"Daft Punk feat. Pharrell Williams"}, "u"}}, true},
		{"beyond the top three", rick, []Candidate{
			{"Other", []string{"Rick Astley"}, "u"}, {"Other", []string{"Rick Astley"}, "u"},
			{"Other", []string{"Rick Astley"}, "u"}, {"Never Gonna Give You Up", []string{"Rick Astley"}, "u"}}, false},
		{"no link", rick, []Candidate{{"Never Gonna Give You Up", []string{"Rick Astley"}, ""}}, false},
	}
	for _, c := range cases {
		if _, ok := Best(c.track, c.cands); ok != c.ok {
			t.Errorf("%s: ok %v", c.name, ok)
		}
	}
}
