package bot

import (
	"strings"
	"testing"
	"time"

	"tally-bot/internal/hook"
	"tally-bot/internal/music"
)

// ignoredHook is a hook that hands each alarm to the returned channel.
func ignoredHook(b *Bot) <-chan hook.Alarm {
	got := make(chan hook.Alarm, 4)
	b.EnableHook(func(a hook.Alarm) error { got <- a; return nil }, allowed)
	return got
}

func nextIgnored(t *testing.T, got <-chan hook.Alarm) hook.MusicIgnored {
	t.Helper()
	select {
	case a := <-got:
		m, ok := a.(hook.MusicIgnored)
		if !ok {
			t.Fatalf("alarm %T", a)
		}
		return m
	case <-time.After(2 * time.Second):
		t.Fatal("no alarm")
	}
	return hook.MusicIgnored{}
}

func none(t *testing.T, got <-chan hook.Alarm) {
	t.Helper()
	select {
	case a := <-got:
		t.Errorf("unexpected alarm %s", a.Text())
	case <-time.After(50 * time.Millisecond):
	}
}

func TestMusicSkippedReportsOncePerMessage(t *testing.T) {
	b, _ := musicBot(t)
	got := ignoredHook(b)

	m := msg(1, "https://open.spotify.com/album/42xyz?si=abc and https://example.com/page/9")
	b.musicSkipped(allowed, m)
	a := nextIgnored(t, got)
	if a.Channel != allowed || a.Message != 1 || a.Host != "open.spotify.com" || a.Shape != "/album/*" || a.Reason != "not-a-track" {
		t.Errorf("alarm %+v", a)
	}
	if strings.Contains(a.Text(), "42xyz") || strings.Contains(a.Text(), "abc") {
		t.Errorf("alarm carries the link's ids: %s", a.Text())
	}
	b.musicSkipped(allowed, m) // a replayed event
	b.reportIgnored(allowed, m, music.Skip("https://open.spotify.com/track/x", music.NoMatch))
	none(t, got)

	b.musicSkipped(allowed, msg(2, "see https://Example.com/Some_Thing/x"))
	if a := nextIgnored(t, got); a.Host != "example.com" || a.Shape != "/*/*" || a.Reason != "unrecognised-host" {
		t.Errorf("alarm %+v", a)
	}

	b.musicSkipped(elsewhere, msg(3, "https://example.com/"))
	bot := msg(4, "https://example.com/")
	bot.Author.Bot = true
	b.musicSkipped(allowed, bot)
	b.musicSkipped(allowed, msg(5, "https://open.spotify.com/track/a no other link"))
	none(t, got)
}

func TestReplyMusicReportsNoMatch(t *testing.T) {
	b, api := musicBot(t)
	got := ignoredHook(b)
	l := "https://open.spotify.com/track/unknown"
	b.replyMusic(allowed, msg(7, l), []string{l})
	if a := nextIgnored(t, got); a.Message != 7 || a.Host != "open.spotify.com" || a.Shape != "/track/*" || a.Reason != "no-match" {
		t.Errorf("alarm %+v", a)
	}
	if len(api.sent) != 0 {
		t.Errorf("posted %+v", api.sent)
	}
}
