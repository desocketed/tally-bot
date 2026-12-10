package music

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestFindWithYouTube(t *testing.T) {
	for _, tc := range []struct {
		name, text string
		want       []string
	}{
		{"youtube music", "https://music.youtube.com/watch?v=dQw4w9WgXcQ&si=x",
			[]string{"https://music.youtube.com/watch?v=dQw4w9WgXcQ&si=x"}},
		{"youtube", "<https://www.youtube.com/watch?list=PL1&v=dQw4w9WgXcQ>",
			[]string{"https://www.youtube.com/watch?list=PL1&v=dQw4w9WgXcQ"}},
		{"mobile youtube", "https://m.youtube.com/watch?v=dQw4w9WgXcQ", []string{"https://m.youtube.com/watch?v=dQw4w9WgXcQ"}},
		{"youtu.be", "https://youtu.be/dQw4w9WgXcQ?t=42", []string{"https://youtu.be/dQw4w9WgXcQ?t=42"}},
		{"with a service link", "https://open.spotify.com/track/abc https://youtu.be/dQw4w9WgXcQ",
			[]string{"https://open.spotify.com/track/abc", "https://youtu.be/dQw4w9WgXcQ"}},
		{"channel, shorts, playlist", "https://www.youtube.com/@rick https://www.youtube.com/shorts/dQw4w9WgXcQ " +
			"https://www.youtube.com/playlist?list=PL1 https://music.youtube.com/browse/MPREb_x", nil},
		{"bad video ids", "https://www.youtube.com/watch?v=short https://youtu.be/dQw4w9WgXcQ/x https://youtu.be/dQw4w9WgXc!", nil},
		{"lookalike host", "https://youtube.com.evil.example/watch?v=dQw4w9WgXcQ https://notyoutu.be/dQw4w9WgXcQ", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := FindWithYouTube(tc.text); !slices.Equal(got, tc.want) {
				t.Errorf("FindWithYouTube(%q) = %v, want %v", tc.text, got, tc.want)
			}
			if got := Find(tc.text); slices.ContainsFunc(got, func(l string) bool { return strings.HasPrefix(Key(l), "yt:") }) {
				t.Errorf("Find returned a YouTube link: %v", got)
			}
		})
	}
}

func TestYouTubeKey(t *testing.T) {
	for _, l := range []string{"https://music.youtube.com/watch?v=dQw4w9WgXcQ", "https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=1",
		"https://m.youtube.com/watch?v=dQw4w9WgXcQ", "https://youtu.be/dQw4w9WgXcQ"} {
		if k := Key(l); k != "yt:dQw4w9WgXcQ" {
			t.Errorf("Key(%s) = %q", l, k)
		}
	}
	link, s, ok := FromKey("yt:dQw4w9WgXcQ")
	if !ok || s != YouTubeMusic || link != "https://music.youtube.com/watch?v=dQw4w9WgXcQ" {
		t.Errorf("FromKey: %q %v %v", link, s, ok)
	}
	if _, _, ok := FromKey("yt:short"); ok {
		t.Error("a bad video id rebuilt a link")
	}
	if !OnYouTubeMusic("https://music.youtube.com/watch?v=dQw4w9WgXcQ") || OnYouTubeMusic("https://youtu.be/dQw4w9WgXcQ") {
		t.Error("OnYouTubeMusic")
	}
}

func TestParseNext(t *testing.T) {
	for _, tc := range []struct {
		file, id string
		want     Song
		official bool
	}{
		{"ytm_next_atv.json", "lYBUbBu4W08", Song{VideoID: "lYBUbBu4W08", Title: "Never Gonna Give You Up",
			Artists: []string{"Rick Astley"}, VideoType: "MUSIC_VIDEO_TYPE_ATV"}, true},
		{"ytm_next_omv.json", "dQw4w9WgXcQ", Song{VideoID: "dQw4w9WgXcQ", Title: "Never Gonna Give You Up",
			Artists: []string{"Rick Astley"}, VideoType: "MUSIC_VIDEO_TYPE_OMV"}, true},
		{"ytm_next_ugc.json", "uGcVideo123", Song{VideoID: "uGcVideo123", Title: "Never Gonna Give You Up (my cover)",
			Artists: []string{"Some Uploader"}, VideoType: "MUSIC_VIDEO_TYPE_UGC"}, false},
	} {
		s, err := ParseNext(fixture(t, tc.file), tc.id)
		if err != nil || s.VideoID != tc.want.VideoID || s.Title != tc.want.Title ||
			!slices.Equal(s.Artists, tc.want.Artists) || s.VideoType != tc.want.VideoType || s.Official() != tc.official {
			t.Errorf("%s: %+v %v", tc.file, s, err)
		}
	}
	if _, err := ParseNext(fixture(t, "ytm_next_atv.json"), "dQw4w9WgXcQ"); !errors.Is(err, ErrNoTrack) {
		t.Errorf("another video's queue: %v", err)
	}
}

// videoClient answers the watch queue with file for videoID, and the iTunes
// and Deezer searches with their fixtures.
func videoClient(t *testing.T, videoID, file string) (*Client, *[]string) {
	var seen []string
	c, _ := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path)
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/music.youtube.com/youtubei/v1/next":
			var body struct {
				Context struct {
					Client struct{ ClientName string } `json:"client"`
				} `json:"context"`
				VideoID string `json:"videoId"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Context.Client.ClientName != "WEB_REMIX" || body.VideoID != videoID {
				t.Errorf("next body %+v (%v)", body, err)
			}
			w.Write(fixture(t, file))
		case r.Method == http.MethodPost && r.URL.Path == "/music.youtube.com/youtubei/v1/search":
			w.Write(fixture(t, "ytm_search.json"))
		case r.URL.Path == "/itunes.apple.com/search":
			w.Write(fixture(t, "itunes_search.json"))
		case r.URL.Path == "/api.deezer.com/search" && r.URL.Query().Get("q") == `artist:"Rick Astley" track:"Never Gonna Give You Up"`:
			w.Write(fixture(t, "deezer_search.json"))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			http.NotFound(w, r)
		}
	})
	return c, &seen
}

func TestResolveYouTubeTrack(t *testing.T) {
	for _, tc := range []struct{ link, id, file string }{
		{"https://www.youtube.com/watch?v=lYBUbBu4W08", "lYBUbBu4W08", "ytm_next_atv.json"},
		{"https://youtu.be/dQw4w9WgXcQ", "dQw4w9WgXcQ", "ytm_next_omv.json"},
		{"https://music.youtube.com/watch?v=dQw4w9WgXcQ&si=x", "dQw4w9WgXcQ", "ytm_next_omv.json"},
	} {
		c, _ := videoClient(t, tc.id, tc.file)
		r, err := c.Resolve(context.Background(), tc.link)
		if err != nil || !r.Found {
			t.Fatalf("%s: %+v %v", tc.link, r, err)
		}
		want := map[Service]string{
			YouTubeMusic: YouTubeMusicURL(tc.id),
			Apple:        "https://music.apple.com/us/album/never-gonna-give-you-up/1559885420?i=1559885421",
			Deezer:       "https://www.deezer.com/track/3786363472",
		}
		if r.Key != "yt:"+tc.id || r.From != YouTubeMusic || r.YouTube.URL != WatchURL(tc.id) ||
			r.Track != (Track{Title: "Never Gonna Give You Up", Artist: "Rick Astley"}) || !maps.Equal(r.Links, want) {
			t.Errorf("%s: %+v", tc.link, r)
		}
	}
}

func TestResolveYouTubeUpload(t *testing.T) {
	c, seen := videoClient(t, "uGcVideo123", "ytm_next_ugc.json")
	r, err := c.Resolve(context.Background(), "https://www.youtube.com/watch?v=uGcVideo123")
	if err != nil || r.Found || len(r.Links) != 1 || r.Track != (Track{}) {
		t.Errorf("a cover was taken as the track: %+v %v", r, err)
	}
	if want := []string{"/music.youtube.com/youtubei/v1/next", "/music.youtube.com/youtubei/v1/search"}; !slices.Equal(*seen, want) {
		t.Errorf("requests %v, want %v", *seen, want)
	}
}

// An artist's own upload (a UGC video on their channel, featured artist in
// the title) is matched to the official song through the songs search.
func TestResolveYouTubeArtistUpload(t *testing.T) {
	for _, link := range []string{"https://youtu.be/aRtistUp001", "https://www.youtube.com/watch?v=aRtistUp001&si=x"} {
		c, _ := videoClient(t, "aRtistUp001", "ytm_next_ugc_artist.json")
		r, err := c.Resolve(context.Background(), link)
		if err != nil || !r.Found {
			t.Fatalf("%s: %+v %v", link, r, err)
		}
		want := map[Service]string{
			YouTubeMusic: YouTubeMusicURL("lYBUbBu4W08"),
			Apple:        "https://music.apple.com/us/album/never-gonna-give-you-up/1559885420?i=1559885421",
			Deezer:       "https://www.deezer.com/track/3786363472",
		}
		if r.Key != "yt:aRtistUp001" || r.From != YouTubeMusic || r.YouTube.URL != WatchURL("lYBUbBu4W08") ||
			r.Track != (Track{Title: "Never Gonna Give You Up", Artist: "Rick Astley"}) || !maps.Equal(r.Links, want) {
			t.Errorf("%s: %+v", link, r)
		}
	}
}
