package bot

import (
	"testing"

	"github.com/disgoorg/disgo/discord"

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
