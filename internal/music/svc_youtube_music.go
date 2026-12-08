package music

import (
	"net/url"
	"strings"
)

// YouTubeMusic is found for every track by the YouTube Music search itself
// (see Client.lookup). Its keys are "yt:<videoId>", from YouTube and YouTube
// Music watch links, which Find only returns with YouTube included.
const YouTubeMusic Service = "youtube_music"

var youTubeMusicDef = Def{
	ID: YouTubeMusic, Name: "YouTube Music", Saveable: true,
	Short: "yt", Hosts: youTubeHosts,
	TrackID: func(u *url.URL, _ []string) string { return YouTubeVideoID(u) },
	Link:    func(id string) (string, bool) { return YouTubeMusicURL(id), validVideoID(id) },
}

// youTubeHosts are the hosts of YouTube watch links, without "www.".
var youTubeHosts = []string{"youtube.com", "m.youtube.com", "music.youtube.com", "youtu.be"}

// YouTubeMusicURL is a video's YouTube Music link.
func YouTubeMusicURL(videoID string) string { return "https://music.youtube.com/watch?v=" + videoID }

// YouTubeVideoID is the video of a watch link: youtube.com/watch?v=,
// music.youtube.com/watch?v= or youtu.be/<id>. Empty for anything else.
func YouTubeVideoID(u *url.URL) string {
	var id string
	switch strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.") {
	case "youtu.be":
		seg := strings.FieldsFunc(u.Path, func(r rune) bool { return r == '/' })
		if len(seg) == 1 {
			id = seg[0]
		}
	case "youtube.com", "m.youtube.com", "music.youtube.com":
		if strings.TrimSuffix(u.Path, "/") == "/watch" {
			id = u.Query().Get("v")
		}
	}
	if !validVideoID(id) {
		return ""
	}
	return id
}

// OnYouTubeMusic reports whether link is a music.youtube.com link.
func OnYouTubeMusic(link string) bool {
	u, err := url.Parse(link)
	return err == nil && strings.EqualFold(u.Hostname(), "music.youtube.com")
}

// validVideoID is eleven characters of YouTube's URL-safe base64.
func validVideoID(id string) bool {
	if len(id) != 11 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}
