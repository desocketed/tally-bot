package bot

import (
	"testing"
	"time"

	dbot "github.com/disgoorg/disgo/bot"
	"github.com/disgoorg/disgo/cache"
	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/hook"
)

func TestBotConversationGates(t *testing.T) {
	const self = 99
	botMsg := func(id, author snowflake.ID) discord.Message {
		return discord.Message{ID: id, Author: discord.User{ID: author, Bot: true}}
	}
	at := time.Unix(1000, 0)
	b := newBot(t, &fakeAPI{})
	b.clock = clock{at}
	b.EnableHook(func(hook.Alarm) error { return nil }, allowed)

	// Channel gate: outside the hook channels nothing is counted.
	b.botConversation(elsewhere, botMsg(1, 5), self)
	if _, ok := b.botConversation(elsewhere, botMsg(2, 6), self); ok {
		t.Error("outside the hook channels")
	}

	// Humans and our own messages do not count towards a conversation.
	human := discord.Message{ID: 3, Author: discord.User{ID: 7}}
	b.botConversation(allowed, human, self)
	b.botConversation(allowed, discord.Message{ID: 4, Author: discord.User{ID: self, Bot: true}}, self)
	b.botConversation(allowed, botMsg(5, 5), self)
	// Our own post just now keeps us quiet.
	if _, ok := b.botConversation(allowed, botMsg(6, 6), self); ok {
		t.Error("quiet after our own post")
	}

	// Later, with a fake clock moved on, two bots make a conversation.
	b.clock = clock{at.Add(hook.BotQuiet + hook.BotWindow)}
	b.botConversation(allowed, botMsg(7, 5), self)
	c, ok := b.botConversation(allowed, botMsg(8, 6), self)
	if !ok || c.Channel != allowed || c.LastMessage != 8 || c.Bots != 2 {
		t.Errorf("conversation: %+v, %v", c, ok)
	}
}

func TestSelfIDFallsBackToApplication(t *testing.T) {
	c := &dbot.Client{ApplicationID: 99, Caches: cache.New()}
	if got := selfID(c); got != 99 {
		t.Errorf("empty self-user cache: %v", got)
	}
	c.Caches.SetSelfUser(discord.OAuth2User{User: discord.User{ID: 98}})
	if got := selfID(c); got != 98 {
		t.Errorf("cached self user: %v", got)
	}
}

func TestBotConversationHookOff(t *testing.T) {
	b := newBot(t, &fakeAPI{})
	m := discord.Message{ID: 1, Author: discord.User{ID: 5, Bot: true}}
	b.botConversation(allowed, m, 99)
	if _, ok := b.botConversation(allowed, m, 99); ok {
		t.Error("hook off")
	}
}
