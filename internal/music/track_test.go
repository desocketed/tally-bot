package music

import (
	"errors"
	"os"
	"testing"
)

func TestParseFixtures(t *testing.T) {
	for _, tc := range []struct {
		file  string
		parse func([]byte) (Track, error)
		want  Track
	}{
		{"spotify_meta.html", ParseSpotify, Track{"Never Gonna Give You Up", "Rick Astley"}},
		{"tidal_meta.html", ParseTidal, Track{"Internal Calm", "Afterhour Chillout"}},
		{"itunes_lookup.json", ParseITunes, Track{"Never Gonna Give You Up", "Rick Astley"}},
		{"deezer_track.json", ParseDeezer, Track{"Harder, Better, Faster, Stronger", "Daft Punk"}},
		{"soundcloud_oembed.json", ParseSoundCloud, Track{"Flickermood", "Forss"}},
	} {
		b, err := os.ReadFile("testdata/" + tc.file)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := tc.parse(b); err != nil || got != tc.want {
			t.Errorf("%s: got %+v %v, want %+v", tc.file, got, err, tc.want)
		}
	}
}

func TestParseNoTrack(t *testing.T) {
	for name, tc := range map[string]struct {
		parse func([]byte) (Track, error)
		body  string
	}{
		"spotify not a song":      {ParseSpotify, `<meta property="og:type" content="music.album"/><meta property="og:title" content="X"/>`},
		"spotify no artist":       {ParseSpotify, `<meta property="og:type" content="music.song"/><meta property="og:title" content="X"/>`},
		"tidal unexpected title":  {ParseTidal, `<meta property="og:title" content="Something"><meta property="og:description" content="Listen to X on TIDAL">`},
		"itunes album only":       {ParseITunes, `{"results":[{"kind":"album","trackName":"X","artistName":"Y"}]}`},
		"deezer unknown id":       {ParseDeezer, `{"error":{"type":"DataException","message":"no data","code":800}}`},
		"soundcloud other author": {ParseSoundCloud, `{"title":"Song by Someone","author_name":"Uploader"}`},
	} {
		if got, err := tc.parse([]byte(tc.body)); !errors.Is(err, ErrNoTrack) {
			t.Errorf("%s: got %+v %v, want ErrNoTrack", name, got, err)
		}
	}
}

func TestMetaEntities(t *testing.T) {
	m := meta([]byte(`<META NAME="music:musician_description" CONTENT="Simon &amp; Garfunkel"><meta property="og:title" content="first"><meta property="og:title" content="second">`))
	if m["music:musician_description"] != "Simon & Garfunkel" || m["og:title"] != "first" {
		t.Errorf("meta = %v", m)
	}
}

func TestSourceFor(t *testing.T) {
	for link, want := range map[string]string{
		"https://open.spotify.com/intl-de/track/4PTG3Z6ehGkBFwjybzWkR8?si=x": "https://open.spotify.com/track/4PTG3Z6ehGkBFwjybzWkR8",
		"https://music.apple.com/gb/album/x/1559523357?i=1559523359":         "https://itunes.apple.com/lookup?country=gb&id=1559523359",
		"https://music.apple.com/us/song/never-gonna-give-you-up/1559523359": "https://itunes.apple.com/lookup?country=us&id=1559523359",
		"https://tidal.com/browse/track/77646168?u":                          "https://tidal.com/track/77646168",
		"https://listen.tidal.com/track/77646168":                            "https://tidal.com/track/77646168",
		"https://www.deezer.com/en/track/3135556":                            "https://api.deezer.com/track/3135556",
		"https://soundcloud.com/forss/flickermood?utm_source=clipboard":      "https://soundcloud.com/oembed?format=json&url=https%3A%2F%2Fsoundcloud.com%2Fforss%2Fflickermood",
		"https://m.soundcloud.com/forss/flickermood":                         "https://soundcloud.com/oembed?format=json&url=https%3A%2F%2Fsoundcloud.com%2Fforss%2Fflickermood",
	} {
		if src, ok := sourceFor(link); !ok || src.url != want {
			t.Errorf("sourceFor(%q) = %q %v, want %q", link, src.url, ok, want)
		}
	}
	if _, ok := sourceFor("https://www.deezer.com/track/abc"); ok {
		t.Error("a non-numeric deezer id has no source")
	}
}
