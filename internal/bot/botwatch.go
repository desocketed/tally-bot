package bot

import (
	"log/slog"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/hook"
	"ping-groups/internal/logging"
	"ping-groups/internal/rules"
)

// botConversation records m, posted in channel, and returns the conversation
// to report: nothing while the hook is off or outside its channels (threads
// included), for humans, and for the bot's own messages, which only start its
// quiet time.
func (b *Bot) botConversation(channel snowflake.ID, m discord.Message, self snowflake.ID) (hook.BotConversation, bool) {
	if b.hook == nil || !b.modeIn(rules.Hook, channel).On() {
		return hook.BotConversation{}, false
	}
	now := b.clock.Now()
	switch {
	case m.Author.ID == self:
		b.botWatch.Own(channel, now)
		return hook.BotConversation{}, false
	case !m.Author.Bot:
		return hook.BotConversation{}, false
	}
	return b.botWatch.Bot(channel, m.ID, m.Author.ID, now)
}

// watchBots tells the manager, ids only, when other bots are talking in a
// hook channel the bot has not joined lately. It never replies.
func (b *Bot) watchBots(e *events.GuildMessageCreate) {
	c, ok := b.botConversation(e.ChannelID, e.Message, e.Client().ID())
	if !ok {
		return
	}
	slog.Info("hook: bot conversation", "channel", c.Channel, "last_message", c.LastMessage, "bots", c.Bots)
	go func() {
		if err := b.hook(c); err != nil {
			slog.Warn("hook: not delivered", logging.KeyErr, err)
		}
	}()
}
