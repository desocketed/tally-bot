package music

import (
	"slices"
	"testing"
)

// TestRegistryOrder pins what the registry replaced: the button order, the
// keyless catalogs searched, and every service's name.
func TestRegistryOrder(t *testing.T) {
	if got := Searchable(); !slices.Equal(got, []Service{YouTubeMusic, Apple, Deezer, Spotify}) {
		t.Errorf("searchable %v", got)
	}
	var cats []Service
	for _, d := range Services() {
		if d.Search != nil {
			cats = append(cats, d.ID)
		}
	}
	if !slices.Equal(cats, []Service{Apple, Deezer}) {
		t.Errorf("catalogs %v", cats)
	}
	names := map[Service]string{Spotify: "Spotify", Apple: "Apple Music", YouTubeMusic: "YouTube Music",
		Tidal: "Tidal", Deezer: "Deezer", SoundCloud: "SoundCloud", "nope": "nope"}
	for s, n := range names {
		if s.Name() != n || s.Valid() != (s != "nope") {
			t.Errorf("%s: %q %v", s, s.Name(), s.Valid())
		}
	}
}

func TestKeyRoundTrip(t *testing.T) {
	cases := []struct{ link, key string }{
		{"https://open.spotify.com/track/4PTG3Z6ehGkBFwjybzWkR8?si=abc", "sp:4PTG3Z6ehGkBFwjybzWkR8"},
		{"https://open.spotify.com/intl-de/track/4PTG3Z6ehGkBFwjybzWkR8", "sp:4PTG3Z6ehGkBFwjybzWkR8"},
		{"https://music.apple.com/gb/album/x/1559885420?i=1559885421", "am:gb:1559885421"},
		{"https://music.apple.com/us/song/never-gonna-give-you-up/1559885421", "am:us:1559885421"},
		{"https://www.deezer.com/en/track/3135556", "dz:3135556"},
		{"https://tidal.com/browse/track/1234", "td:1234"},
		{"https://soundcloud.com/rick/never", "sc:rick/never"},
	}
	for _, c := range cases {
		k := Key(c.link)
		if k != c.key {
			t.Errorf("Key(%s) = %q, want %q", c.link, k, c.key)
			continue
		}
		link, _, ok := FromKey(k)
		if !ok || Key(link) != k {
			t.Errorf("FromKey(%s) = %q %v", k, link, ok)
		}
	}
	for _, bad := range []string{"", "sp:", "am:us", "zz:1", "dz:abc", "am:usa:1"} {
		if _, _, ok := FromKey(bad); ok {
			t.Errorf("FromKey(%q) accepted", bad)
		}
	}
}
