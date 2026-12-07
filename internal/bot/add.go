package bot

import (
	"log/slog"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/events"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/button"
	"ping-groups/internal/card"
	"ping-groups/internal/group"
	"ping-groups/internal/logging"
)

var notAdder = notice("Not allowed", "Only the creator, a member or a moderator can add people.")

func isMod(e *events.ComponentInteractionCreate) bool {
	m := e.Member()
	return m != nil && m.Permissions.Has(discord.PermissionManageMessages)
}

// openPicker answers the Add people button with the user select.
func (b *Bot) openPicker(e *events.ComponentInteractionCreate, role snowflake.ID) {
	b.mu.Lock()
	g, ok := b.st.Group(role)
	b.mu.Unlock()
	msg := ephemeral(ended)
	switch {
	case !ok:
	case !g.CanAdd(e.User().ID, isMod(e)):
		msg = ephemeral(notAdder)
	case g.Free() == 0:
		msg = ephemeral(fail(group.ErrFull))
	default:
		msg = button.AddPicker(role, g.Free())
	}
	if err := e.CreateMessage(msg); err != nil {
		slog.Warn("open add picker", logging.KeyRole, role, logging.KeyErr, err)
	}
}

// onPick handles the user select: each picked person joins like a self-join.
func (b *Bot) onPick(e *events.ComponentInteractionCreate, role snowflake.ID) {
	data := e.UserSelectMenuInteractionData()
	answer := b.addPeople(role, e.User().ID, isMod(e), data.Values, data.Users())
	if err := e.UpdateMessage(discord.MessageUpdate{
		Content: &answer, Components: &[]discord.LayoutComponent{},
		AllowedMentions: &discord.AllowedMentions{},
	}); err != nil {
		slog.Warn("answer add people", logging.KeyRole, role, logging.KeyErr, err)
	}
}

// addPeople joins every picked person that fits and is not a bot, then
// refreshes the card. It returns the ephemeral answer.
func (b *Bot) addPeople(role, adder snowflake.ID, mod bool, picked []snowflake.ID, resolved []discord.User) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	g, ok := b.st.Group(role)
	if !ok {
		return ended
	}
	if !g.CanAdd(adder, mod) {
		return notAdder
	}
	bots := map[snowflake.ID]bool{}
	for _, u := range resolved {
		bots[u.ID] = u.Bot
	}
	var added, skipped []snowflake.ID
	for _, u := range picked {
		if bots[u] || g.Join(u) != nil {
			skipped = append(skipped, u)
			continue
		}
		if err := b.api.AddMemberRole(g.Guild, u, role); err != nil {
			slog.Warn("add role", logging.KeyRole, role, logging.KeyUser, u, logging.KeyErr, err)
			_ = g.Leave(u)
			skipped = append(skipped, u)
			continue
		}
		added = append(added, u)
	}
	if len(added) > 0 {
		if err := b.st.PutGroup(g); err != nil {
			return fail(err)
		}
		if _, err := b.api.UpdateMessage(g.Channel, g.Message, card.Update(g, false)); err != nil {
			slog.Warn("update card", logging.KeyRole, role, logging.KeyErr, err)
		}
	}
	return addAnswer(added, skipped)
}

func addAnswer(added, skipped []snowflake.ID) string {
	if len(added) == 0 {
		return notice("Nobody was added", "They may be in already, a bot, or the group is full.")
	}
	out := "Added" + mentions(added) + "."
	if len(skipped) > 0 {
		out += "\nSkipped" + mentions(skipped) + " (already in, a bot, or no room)."
	}
	return out
}

func mentions(ids []snowflake.ID) string {
	s := ""
	for _, id := range ids {
		s += " " + discord.UserMention(id)
	}
	return s
}
