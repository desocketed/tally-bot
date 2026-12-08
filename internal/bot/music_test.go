package bot

import (
	"context"
	"errors"
	"testing"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/music"
)

type fakeFinder map[string]music.Video // missing link: not sure

func (f fakeFinder) YouTube(_ context.Context, link string) (music.Video, bool, error) {
	if link == "https://open.spotify.com/track/broken" {
		return music.Video{}, false, errors.New("odesli down")
	}
	v, ok := f[link]
	return v, ok, nil
}

const allowed, elsewhere = snowflake.ID(10), snowflake.ID(11)

func musicBot(t *testing.T) (*Bot, *fakeAPI) {
	api := &fakeAPI{}
	b := newBot(t, api)
	b.EnableMusic(fakeFinder{
		"https://open.spotify.com/track/a": {URL: "https://www.youtube.com/watch?v=A"},
		"https://tidal.com/track/1":        {URL: "https://www.youtube.com/watch?v=A"},
		"https://deezer.com/track/2":       {URL: "https://www.youtube.com/watch?v=B"},
	}, allowed)
	return b, api
}

func msg(id snowflake.ID, text string) discord.Message {
	return discord.Message{ID: id, Content: text}
}

func TestMusicLinksGate(t *testing.T) {
	b, _ := musicBot(t)
	link := "https://open.spotify.com/track/a"
	if got := b.musicLinks(elsewhere, msg(1, link)); got != nil {
		t.Errorf("outside the allow-list: %v", got)
	}
	bot := msg(2, link)
	bot.Author.Bot = true
	if got := b.musicLinks(allowed, bot); got != nil {
		t.Errorf("bot author: %v", got)
	}
	if got := b.musicLinks(allowed, msg(3, "https://youtu.be/x")); got != nil {
		t.Errorf("youtube link: %v", got)
	}
	if got := b.musicLinks(allowed, msg(4, link)); len(got) != 1 {
		t.Errorf("allowed: %v", got)
	}
	if got := b.musicLinks(allowed, msg(4, link)); got != nil {
		t.Errorf("repeat of the same message: %v", got)
	}

	// The general allow-list neither enables nor limits music.
	b.Restrict(elsewhere)
	if got := b.musicLinks(allowed, msg(5, link)); len(got) != 1 {
		t.Errorf("music channel outside the general list: %v", got)
	}
	empty := newBot(t, &fakeAPI{})
	empty.EnableMusic(fakeFinder{})
	if got := empty.musicLinks(allowed, msg(6, link)); got != nil {
		t.Errorf("empty music list: %v", got)
	}
	off := New(&fakeAPI{}, nil, nil)
	off.Restrict(allowed)
	if got := off.musicLinks(allowed, msg(7, link)); got != nil {
		t.Errorf("music off: %v", got)
	}
}

func TestReplyMusic(t *testing.T) {
	b, api := musicBot(t)
	m := msg(7, "")
	b.replyMusic(allowed, m, []string{"https://open.spotify.com/track/a", "https://tidal.com/track/1",
		"https://open.spotify.com/track/broken", "https://deezer.com/track/2"})
	if len(api.sent) != 1 {
		t.Fatalf("%d messages, want 1", len(api.sent))
	}
	s := api.sent[0]
	if s.channel != allowed || s.msg.Content != "https://www.youtube.com/watch?v=A\nhttps://www.youtube.com/watch?v=B" {
		t.Errorf("sent %q to %v", s.msg.Content, s.channel)
	}
	if r := s.msg.MessageReference; r == nil || *r.MessageID != 7 {
		t.Error("not a reply to the message")
	}
	if am := s.msg.AllowedMentions; am == nil || am.RepliedUser || len(am.Parse) != 0 {
		t.Error("the reply may ping")
	}
	if s.msg.Flags.Has(discord.MessageFlagSuppressEmbeds) {
		t.Error("the YouTube link should embed")
	}
}

func TestReplyMusicNothingSure(t *testing.T) {
	b, api := musicBot(t)
	b.replyMusic(allowed, msg(8, ""), []string{"https://soundcloud.com/x/fan-remix", "https://open.spotify.com/track/broken"})
	if len(api.sent) != 0 {
		t.Errorf("posted %d messages without an official video", len(api.sent))
	}
}
