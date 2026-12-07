// Package button encodes and decodes the card's component custom IDs and
// builds the "Ping now" modal.
package button

import (
	"errors"
	"strings"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/group"
)

type Action string

const (
	Join   Action = "join"
	Leave  Action = "leave"
	Ping   Action = "ping"
	End    Action = "end"
	Remind Action = "remind"
	// Add opens the user select; AddPick is that select.
	Add     Action = "add"
	AddPick Action = "addpick"
	// PingSubmit is the custom ID prefix of the ping modal.
	PingSubmit Action = "pingmsg"
)

var ErrUnknown = errors.New("unknown component")

// ID is the custom ID of action on the group with role.
func ID(a Action, role snowflake.ID) string { return string(a) + ":" + role.String() }

// Parse splits a custom ID made by ID.
func Parse(customID string) (Action, snowflake.ID, error) {
	a, r, ok := strings.Cut(customID, ":")
	role, err := snowflake.Parse(r)
	if !ok || err != nil {
		return "", 0, ErrUnknown
	}
	switch Action(a) {
	case Join, Leave, Ping, End, Remind, PingSubmit, Add, AddPick:
		return Action(a), role, nil
	}
	return "", 0, ErrUnknown
}

// Leads are the remind select's choices; 0 clears the reminder.
var Leads = []struct {
	Label string
	Lead  time.Duration
}{
	{"15 min before the end", 15 * time.Minute},
	{"1 h before the end", time.Hour},
	{"No reminder", 0},
}

// Lead decodes a remind select value.
func Lead(value string) (time.Duration, error) {
	d, err := time.ParseDuration(value)
	if err != nil || d < 0 {
		return 0, ErrUnknown
	}
	return d, nil
}

const pingInput = "message"

func PingModal(g group.Group) discord.ModalCreate {
	return discord.NewModalCreate(ID(PingSubmit, g.Role), "Ping "+g.Name).
		AddLabel("Message", discord.NewParagraphTextInput(pingInput).
			WithMinLength(1).WithMaxLength(group.MessageMax).WithRequired(true))
}

// MaxPick is Discord's cap on a user select.
const MaxPick = 25

// AddPicker is the ephemeral user select for adding up to free people; free
// below 1 means the group has no limit.
func AddPicker(role snowflake.ID, free int) discord.MessageCreate {
	n := MaxPick
	if free > 0 {
		n = min(free, MaxPick)
	}
	menu := discord.NewUserSelectMenu(ID(AddPick, role), "Pick people to add").
		WithMinValues(1).WithMaxValues(n)
	return discord.MessageCreate{
		Content:         "Who should join?",
		Flags:           discord.MessageFlagEphemeral,
		Components:      []discord.LayoutComponent{discord.NewActionRow(menu)},
		AllowedMentions: &discord.AllowedMentions{},
	}
}

// PingMessage is the channel post for a ping: only the role may be mentioned.
func PingMessage(data discord.ModalSubmitInteractionData, role, from snowflake.ID) discord.MessageCreate {
	msg := strings.TrimSpace(data.Text(pingInput))
	return discord.MessageCreate{
		Content: discord.RoleMention(role) + " " + msg + " — from " + discord.UserMention(from),
		AllowedMentions: &discord.AllowedMentions{
			Parse: []discord.AllowedMentionType{},
			Roles: []snowflake.ID{role},
			Users: []snowflake.ID{},
		},
	}
}
