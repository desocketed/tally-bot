package bot

import (
	"log/slog"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/command"
	"ping-groups/internal/logging"
	"ping-groups/internal/store"
)

// fixID is the Fix it button. It carries no state: the clicker's last attempt
// is in the store, so it keeps working across restarts.
const fixID = "fix"

var gone = notice("Too late to fix that", "Run the command again.")

// retry answers a failed create submit: the short error, and a button that
// reopens the modal with what the person typed. The attempt is stored.
func (b *Bot) retry(user snowflake.ID, data discord.ModalSubmitInteractionData, err error) discord.MessageCreate {
	p := command.Submitted(data)
	b.mu.Lock()
	perr := b.st.PutAttempt(user, store.Attempt{
		At: b.clock.Now(), Name: p.Name, Desc: p.Desc, Duration: p.Duration, Custom: p.Custom, Slots: p.Slots,
	})
	b.mu.Unlock()
	m := ephemeral(fail(err))
	if perr != nil {
		slog.Warn("store attempt", logging.KeyErr, perr)
		return m
	}
	m.Components = []discord.LayoutComponent{discord.NewActionRow(discord.NewPrimaryButton("Fix it", fixID))}
	return m
}

// prefillOf is the modal prefill for the user's stored attempt.
func (b *Bot) prefillOf(user snowflake.ID) (*command.Prefill, bool) {
	b.mu.Lock()
	a, ok := b.st.Attempt(user, b.clock.Now())
	b.mu.Unlock()
	if !ok {
		return nil, false
	}
	return &command.Prefill{Name: a.Name, Desc: a.Desc, Duration: a.Duration, Custom: a.Custom, Slots: a.Slots}, true
}

// fix reopens the create modal with the user's last values.
func (b *Bot) fix(e *events.ComponentInteractionCreate) {
	p, ok := b.prefillOf(e.User().ID)
	var err error
	if ok {
		err = e.Modal(command.Modal(p))
	} else {
		err = e.CreateMessage(ephemeral(gone))
	}
	if err != nil {
		slog.Warn("fix it", logging.KeyErr, err)
	}
}
