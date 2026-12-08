package music

import (
	"encoding/json"
	"os"
	"testing"
)

func TestOfficialFixtures(t *testing.T) {
	for _, tc := range []struct {
		file string
		want Video
		ok   bool
	}{
		{"official_topic.json", Video{URL: "https://www.youtube.com/watch?v=lYBUbBu4W08",
			Title: "Never Gonna Give You Up", Channel: "Rick Astley - Topic"}, true},
		{"fan_upload.json", Video{URL: "https://www.youtube.com/watch?v=abcdefghijk",
			Title: "Small Band - Some Deep Cut (lyrics) [HQ]", Channel: "xX LyricVault Xx"}, false},
	} {
		b, err := os.ReadFile("testdata/" + tc.file)
		if err != nil {
			t.Fatal(err)
		}
		v, ok, err := Official(b)
		if err != nil || ok != tc.ok || v != tc.want {
			t.Errorf("%s: got %+v %v %v, want %+v %v", tc.file, v, ok, err, tc.want, tc.ok)
		}
	}
}

// odesli builds a response for a Spotify track and one YouTube video.
func odesli(title, artist, ytTitle, channel string) []byte {
	links := map[string]any{"spotify": map[string]string{"url": "https://open.spotify.com/track/s", "entityUniqueId": "S"}}
	ents := map[string]any{"S": entity{Type: "song", Title: title, ArtistName: artist}}
	if channel != "" {
		links["youtube"] = map[string]string{"url": "https://www.youtube.com/watch?v=y", "entityUniqueId": "Y"}
		ents["Y"] = entity{Type: "song", Title: ytTitle, ArtistName: channel}
	}
	b, _ := json.Marshal(map[string]any{"entityUniqueId": "S", "linksByPlatform": links, "entitiesByUniqueId": ents})
	return b
}

func TestOfficialHeuristics(t *testing.T) {
	for _, tc := range []struct {
		name                            string
		title, artist, ytTitle, channel string
		ok                              bool
	}{
		{"topic channel", "Hello", "Adele", "Hello", "Adele - Topic", true},
		{"vevo", "Hello", "Adele", "Adele - Hello (Official Music Video)", "AdeleVEVO", true},
		{"artist channel", "Hello", "Adele", "Adele - Hello", "Adele", true},
		{"artist official channel", "Bad Guy", "Billie Eilish", "Billie Eilish - bad guy", "Billie Eilish Official", true},
		{"featured artist channel", "Song", "A & B feat. C", "Song", "C - Topic", true},
		{"remaster tail dropped", "Song (2011 Remaster)", "Band", "Band - Song", "Band", true},
		{"someone else's topic", "Hello", "Adele", "Hello", "Lionel Richie - Topic", false},
		{"other vevo", "Hello", "Adele", "Hello", "SomeoneVEVO", false},
		{"fan channel", "Hello", "Adele", "Adele - Hello (lyrics)", "Lyrics Hub", false},
		{"cover on artist-like channel", "Hello", "Adele", "Rolling in the Deep", "Adele", false},
		{"no youtube", "Hello", "Adele", "", "", false},
		{"no source artist", "Hello", "", "Hello", " - Topic", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, ok, err := Official(odesli(tc.title, tc.artist, tc.ytTitle, tc.channel))
			if err != nil || ok != tc.ok {
				t.Errorf("ok = %v (err %v), want %v", ok, err, tc.ok)
			}
		})
	}
}

func TestOfficialYouTubeMusicOnly(t *testing.T) {
	b := []byte(`{"entityUniqueId":"S","entitiesByUniqueId":{"S":{"title":"Hello","artistName":"Adele"},"Y":{"title":"Hello","artistName":"Adele - Topic"}},
		"linksByPlatform":{"youtubeMusic":{"url":"https://music.youtube.com/watch?v=y","entityUniqueId":"Y"}}}`)
	v, ok, err := Official(b)
	if err != nil || !ok || v.URL != "https://music.youtube.com/watch?v=y" {
		t.Errorf("got %+v %v %v", v, ok, err)
	}
}
