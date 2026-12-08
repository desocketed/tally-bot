package bot

import (
	"strings"
	"testing"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/music"
)

// Posted videos, by track key: a track matched on Apple Music and Deezer, a
// track matched nowhere else, and an upload YouTube Music does not class as
// music (not found).
func init() {
	track := found("yt:lYBUbBu4W08", music.YouTubeMusic, "https://www.youtube.com/watch?v=lYBUbBu4W08", map[music.Service]string{
		music.YouTubeMusic: "https://music.youtube.com/watch?v=lYBUbBu4W08",
		music.Apple:        "https://music.apple.com/us/album/x/1?i=2",
		music.Deezer:       "https://www.deezer.com/track/9",
	})
	track.Track = music.Track{Title: "Never Gonna Give You Up", Artist: "Rick Astley"}
	tracks["yt:lYBUbBu4W08"] = track
	tracks["yt:aloneOnYTM0"] = found("yt:aloneOnYTM0", music.YouTubeMusic, "https://www.youtube.com/watch?v=aloneOnYTM0", map[music.Service]string{
		music.YouTubeMusic: "https://music.youtube.com/watch?v=aloneOnYTM0",
	})
	tracks["yt:uGcVideo123"] = music.Result{Key: "yt:uGcVideo123", From: music.YouTubeMusic,
		Links: map[music.Service]string{music.YouTubeMusic: "https://music.youtube.com/watch?v=uGcVideo123"}}
}

func TestMusicLinksYouTubeInBetaOnly(t *testing.T) {
	b, _ := musicBot(t)
	for i, l := range []string{"https://www.youtube.com/watch?v=lYBUbBu4W08", "https://music.youtube.com/watch?v=lYBUbBu4W08",
		"https://youtu.be/lYBUbBu4W08"} {
		if got := b.musicLinks(allowed, msg(snowflake.ID(20+i), l)); len(got) != 1 {
			t.Errorf("beta channel skipped %s: %v", l, got)
		}
		if got := b.musicLinks(plain, msg(snowflake.ID(30+i), l)); got != nil {
			t.Errorf("v1 channel took %s: %v", l, got)
		}
	}
}

func TestReplyMusicYouTube(t *testing.T) {
	for _, tc := range []struct {
		link, buttons string
	}{
		{"https://www.youtube.com/watch?v=lYBUbBu4W08", "YouTube Music,Apple Music,Deezer,Spotify ⚙,🎧 Mine"},
		{"https://youtu.be/lYBUbBu4W08", "YouTube Music,Apple Music,Deezer,Spotify ⚙,🎧 Mine"},
		{"https://music.youtube.com/watch?v=lYBUbBu4W08", "Apple Music,Deezer,Spotify ⚙,🎧 Mine"},
	} {
		b, api := musicBot(t)
		b.replyMusic(allowed, msg(9, tc.link), []string{tc.link})
		if len(api.sent) != 1 {
			t.Fatalf("%s: %d messages", tc.link, len(api.sent))
		}
		s := api.sent[0].msg
		if s.Content != "🎵 Never Gonna Give You Up — Rick Astley" || strings.Contains(s.Content, "http") {
			t.Errorf("%s: content %q", tc.link, s.Content)
		}
		if s.MessageReference != nil || s.AllowedMentions == nil || len(s.AllowedMentions.Parse) != 0 ||
			!s.Flags.Has(discord.MessageFlagSuppressNotifications) {
			t.Errorf("%s: reply header, mentions or notifications: %+v", tc.link, s)
		}
		if order, _ := buttons(t, s.Components); strings.Join(order, ",") != tc.buttons {
			t.Errorf("%s: buttons %v", tc.link, order)
		}
	}
}

func TestReplyMusicYouTubeSilent(t *testing.T) {
	b, api := musicBot(t)
	b.replyMusic(allowed, msg(9, ""), []string{"https://www.youtube.com/watch?v=uGcVideo123", "https://youtu.be/aloneOnYTM0"})
	if len(api.sent) != 0 {
		t.Errorf("posted %d messages for an upload and a track matched nowhere else", len(api.sent))
	}
}
