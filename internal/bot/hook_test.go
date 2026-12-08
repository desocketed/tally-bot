package bot

import (
	"testing"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/hook"
)

func TestHookEventGate(t *testing.T) {
	const self = 99
	mention := discord.Message{ID: 1, Author: discord.User{ID: 5}, Mentions: []discord.User{{ID: self}}}
	send := func(hook.Event) error { return nil }

	b := newBot(t, &fakeAPI{})
	if _, ok := b.hookEvent(allowed, mention, self); ok {
		t.Error("hook off")
	}
	b.EnableHook(send)
	if _, ok := b.hookEvent(allowed, mention, self); ok {
		t.Error("hook without channels must stay off")
	}
	b.EnableHook(send, allowed)
	if ev, ok := b.hookEvent(allowed, mention, self); !ok || ev.Kind != hook.Mention {
		t.Errorf("hook channel: %+v, %v", ev, ok)
	}
	if _, ok := b.hookEvent(elsewhere, mention, self); ok {
		t.Error("outside the hook channels")
	}

	// The general allow-list neither enables nor limits the hook.
	b.Restrict(elsewhere)
	if _, ok := b.hookEvent(allowed, mention, self); !ok {
		t.Error("hook channel outside the general list")
	}
	if _, ok := b.hookEvent(elsewhere, mention, self); ok {
		t.Error("general list must not widen the hook")
	}
}

func TestThreadUnderListedChannel(t *testing.T) {
	const self, listedThread, otherThread = 99, 20, 21
	mention := discord.Message{ID: 1, Author: discord.User{ID: 5}, Mentions: []discord.User{{ID: self}}}
	b, _ := musicBot(t)
	b.EnableHook(func(hook.Event) error { return nil }, allowed)
	b.SetParents(func(c snowflake.ID) (snowflake.ID, bool) {
		switch c {
		case listedThread:
			return allowed, true
		case otherThread:
			return elsewhere, true
		}
		return 0, false
	})
	if _, ok := b.hookEvent(listedThread, mention, self); !ok {
		t.Error("hook: thread under a listed channel")
	}
	if _, ok := b.hookEvent(otherThread, mention, self); ok {
		t.Error("hook: thread under an unlisted channel")
	}
	link := "https://open.spotify.com/track/a"
	if got := b.musicLinks(listedThread, msg(2, link)); len(got) != 1 {
		t.Errorf("music: thread under a listed channel: %v", got)
	}
	if got := b.musicLinks(otherThread, msg(3, link)); got != nil {
		t.Errorf("music: thread under an unlisted channel: %v", got)
	}
}
