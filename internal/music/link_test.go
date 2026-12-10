package music

import (
	"slices"
	"testing"
)

func TestFind(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		{"spotify track with tracking", "listen https://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC?si=abc ok",
			[]string{"https://open.spotify.com/track/4uLU6hMCjMI75M1A2tKUQC?si=abc"}},
		{"spotify intl track", "https://open.spotify.com/intl-de/track/4PTG3Z6ehGkBFwjybzWkR8",
			[]string{"https://open.spotify.com/intl-de/track/4PTG3Z6ehGkBFwjybzWkR8"}},
		{"spotify album", "https://open.spotify.com/album/1DFixLWuPkv3KT3TnV35m3", nil},
		{"spotify playlist", "https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M", nil},
		{"apple song in album", "(https://music.apple.com/us/album/x/1440857781?i=1440857795).",
			[]string{"https://music.apple.com/us/album/x/1440857781?i=1440857795"}},
		{"apple song", "https://music.apple.com/us/song/never-gonna-give-you-up/1559523359",
			[]string{"https://music.apple.com/us/song/never-gonna-give-you-up/1559523359"}},
		{"apple album", "https://music.apple.com/us/album/x/1440857781", nil},
		{"apple browse", "https://music.apple.com/us/browse", nil},
		{"tidal album", "https://tidal.com/browse/album/77646167", nil},
		{"soundcloud set", "https://soundcloud.com/artist/sets/an-album", nil},
		{"youtube skipped", "https://music.youtube.com/watch?v=dQw4w9WgXcQ https://www.youtube.com/watch?v=dQw4w9WgXcQ https://youtu.be/dQw4w9WgXcQ", nil},
		{"tidal", "<https://tidal.com/browse/track/77646168>", []string{"https://tidal.com/browse/track/77646168"}},
		{"deezer", "**https://www.deezer.com/en/track/3135556**", []string{"https://www.deezer.com/en/track/3135556"}},
		{"soundcloud", "https://soundcloud.com/artist/a-song", []string{"https://soundcloud.com/artist/a-song"}},
		{"soundcloud page", "https://soundcloud.com/discover/sets", nil},
		{"markdown link", "[song](https://open.spotify.com/track/abc)", []string{"https://open.spotify.com/track/abc"}},
		{"lookalike host", "https://open.spotify.com.evil.example/track/abc https://notdeezer.com/track/1", nil},
		{"credentials or port", "https://u:p@open.spotify.com/track/abc https://open.spotify.com:8443/track/abc", nil},
		{"other scheme", "ftp://open.spotify.com/track/abc", nil},
		{"duplicate", "https://open.spotify.com/track/abc https://open.spotify.com/track/abc",
			[]string{"https://open.spotify.com/track/abc"}},
		{"no links", "just chatting about spotify.com", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Find(tc.text); !slices.Equal(got, tc.want) {
				t.Errorf("Find(%q) = %v, want %v", tc.text, got, tc.want)
			}
		})
	}
}

func TestFirstSkipped(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		youTube    bool
		want       Skipped
		ok         bool
	}{
		{"album", "<https://open.spotify.com/album/1A2b?si=x>", false, Skipped{"open.spotify.com", "/album/*", NotATrack}, true},
		{"unknown host", "https://evil.example/%3Cb%3E/x", false, Skipped{"evil.example", "/*/*", UnknownHost}, true},
		{"root", "https://example.com", false, Skipped{"example.com", "/", UnknownHost}, true},
		{"track then other", "https://tidal.com/track/1 https://bandcamp.com/x", false, Skipped{"bandcamp.com", "/x", UnknownHost}, true},
		{"youtube channel in beta", "https://www.youtube.com/@someone", true, Skipped{"www.youtube.com", "/*", NotATrack}, true},
		{"youtube outside beta", "https://youtu.be/dQw4w9WgXcQ", false, Skipped{"youtu.be", "/*", UnknownHost}, true},
		{"youtube video in beta", "https://youtu.be/dQw4w9WgXcQ", true, Skipped{}, false},
		{"no links", "no links here", false, Skipped{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, ok := FirstSkipped(tc.text, tc.youTube, nil); got != tc.want || ok != tc.ok {
				t.Errorf("FirstSkipped(%q) = %+v %v, want %+v %v", tc.text, got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestFindCaps(t *testing.T) {
	text := "https://open.spotify.com/track/a https://open.spotify.com/track/b " +
		"https://open.spotify.com/track/c https://open.spotify.com/track/d"
	if got := Find(text); len(got) != MaxLinks {
		t.Errorf("got %d links, want %d", len(got), MaxLinks)
	}
}
