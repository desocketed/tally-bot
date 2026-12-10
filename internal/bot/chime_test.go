package bot

import (
	"testing"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"tally-bot/internal/hook"
	"tally-bot/internal/rules"
)

func TestChimeGate(t *testing.T) {
	const self, chimeCh, hookOnly, chimeNoHook = 99, 10, 11, 12
	r, err := rules.Parse([]byte(`
[channel.10]
hook = "on"
chime = "on"

[channel.11]
hook = "on"

[channel.12]
chime = "on"
`))
	if err != nil {
		t.Fatal(err)
	}
	b := newBot(t, &fakeAPI{})
	b.SetRules(r, func(c snowflake.ID) (rules.Place, bool) { return rules.Place{Guild: 1, Channel: c}, true })
	named := func(id snowflake.ID) discord.Message {
		return discord.Message{ID: id, Author: discord.User{ID: 5}, Content: "what would Tally say"}
	}
	if _, ok := b.chime(chimeCh, named(1), self); ok {
		t.Error("hook not wired")
	}
	b.UseHook(func(hook.Alarm) error { return nil })

	for _, c := range []snowflake.ID{hookOnly, chimeNoHook} {
		if _, ok := b.chime(c, named(2), self); ok {
			t.Errorf("channel %d: chime needs hook and chime on", c)
		}
	}
	bot := named(3)
	bot.Author.Bot = true
	if _, ok := b.chime(chimeCh, bot, self); ok {
		t.Error("bots never chime")
	}
	pinged := named(4)
	pinged.Mentions = []discord.User{{ID: self}}
	if _, ok := b.chime(chimeCh, pinged, self); ok {
		t.Error("a ping goes through the mention hook, not a chime")
	}
	c, ok := b.chime(chimeCh, named(5), self)
	if !ok || c.Reason != hook.ByName || c.Channel != chimeCh || c.Message != 5 {
		t.Errorf("name chime: %+v %v", c, ok)
	}
	if _, ok := b.chime(chimeCh, named(6), self); ok {
		t.Error("name chime within the cooldown")
	}
}
