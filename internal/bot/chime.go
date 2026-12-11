package bot

import (
	"log/slog"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/snowflake/v2"

	"tally-bot/internal/hook"
	"tally-bot/internal/rules"
)

// ChimeName is the word that, in a chime channel, raises a name chime.
const ChimeName = "tally"

// chime returns the chime to raise for m, posted in channel: nothing unless
// both hook and chime are on there, for bots (the bot itself included) and
// for messages that address the bot, which the mention hook carries.
func (b *Bot) chime(channel snowflake.ID, m discord.Message, self snowflake.ID) (hook.Chime, bool) {
	if b.hook == nil || b.chimes == nil || !b.modeIn(rules.Hook, channel).On() || !b.modeIn(rules.Chime, channel).On() {
		return hook.Chime{}, false
	}
	if m.Author.Bot || m.Author.ID == self || self == 0 {
		return hook.Chime{}, false
	}
	if _, addressed := b.hookEvent(channel, m, self); addressed {
		return hook.Chime{}, false
	}
	return b.chimes.Human(channel, m.ID, m.Author.ID, hook.Names(m.Content, ChimeName), b.clock.Now())
}

// watchChimes tells the manager, ids only, about an unaddressed message in a
// chime channel that names the bot, or about the hourly sample. It never
// replies.
func (b *Bot) watchChimes(e *events.GuildMessageCreate) {
	c, ok := b.chime(e.ChannelID, e.Message, selfID(e.Client()))
	if !ok {
		return
	}
	slog.Info("hook: chime", "reason", c.Reason, "channel", c.Channel, "message", c.Message)
	go b.typing.start(c.Channel)
	b.dispatch(c, CleanroomJob{Trigger: hook.ChimeAlarm, Channel: c.Channel, Message: c.Message, Author: c.Author, Content: e.Message.Content,
		Intent: "chime in unasked (" + string(c.Reason) + ") only if there is something real to add"})
}
