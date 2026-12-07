// Package command defines the create command and its modal.
package command

import (
	"cmp"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/group"
)

const (
	DefaultName = "ping"
	Create      = "create"
	ModalID     = "create"
	inName      = "name"
	inDesc      = "description"
	inLength    = "duration"
	inCustom    = "custom"
	inSlots     = "slots"
	inUsers     = "users"
)

// Path is where the create subcommand lives: /<Top> create, or
// /<Top> <Group> create when Group is set.
type Path struct{ Top, Group string }

// ErrPath is returned for a command name that is not one or two words.
var ErrPath = errors.New("command name must be one word, or two words for a subcommand group")

// ParsePath reads "name" or "name group"; empty means DefaultName.
func ParsePath(s string) (Path, error) {
	f := strings.Fields(strings.ToLower(s))
	switch len(f) {
	case 0:
		return Path{Top: DefaultName}, nil
	case 1:
		return Path{Top: f[0]}, nil
	case 2:
		return Path{Top: f[0], Group: f[1]}, nil
	}
	return Path{}, ErrPath
}

// Commands is what to register for this path.
func (p Path) Commands() []discord.ApplicationCommandCreate {
	create := discord.ApplicationCommandOptionSubCommand{Name: Create, Description: "Start a ping group in this channel"}
	opt := discord.ApplicationCommandOption(create)
	if p.Group != "" {
		opt = discord.ApplicationCommandOptionSubCommandGroup{
			Name: p.Group, Description: "Ping groups",
			Options: []discord.ApplicationCommandOptionSubCommand{create},
		}
	}
	return []discord.ApplicationCommandCreate{discord.SlashCommandCreate{
		Name:        p.Top,
		Description: "Ping groups",
		Contexts:    []discord.InteractionContextType{discord.InteractionContextTypeGuild},
		Options:     []discord.ApplicationCommandOption{opt},
	}}
}

// Matches reports whether d is this path's create command.
func (p Path) Matches(d discord.SlashCommandInteractionData) bool {
	return d.CommandPath() == p.path()
}

func (p Path) path() string {
	if p.Group == "" {
		return "/" + p.Top + "/" + Create
	}
	return "/" + p.Top + "/" + p.Group + "/" + Create
}

// Prefill is a suggestion shown in the modal; the person confirms or edits it.
type Prefill struct {
	Name, Desc, Duration string // Duration is one of the modal's 1h, 3h, tonight, 24h
	Users                []snowflake.ID
}

// Modal builds the create modal; a nil prefill gives the plain form.
func Modal(p *Prefill) discord.ModalCreate {
	opt := discord.NewStringSelectMenuOption
	if p == nil {
		p = &Prefill{}
	}
	name := discord.NewShortTextInput(inName).
		WithMinLength(group.NameMin).WithMaxLength(group.NameMax).WithRequired(true)
	desc := discord.NewParagraphTextInput(inDesc).
		WithMaxLength(group.DescriptionMax).WithRequired(false)
	if p.Name != "" {
		name = name.WithValue(p.Name)
	}
	if p.Desc != "" {
		desc = desc.WithValue(p.Desc)
	}
	length := func(label, v string) discord.StringSelectMenuOption {
		return opt(label, v).WithDefault(v == cmp.Or(p.Duration, "1h"))
	}
	m := discord.NewModalCreate(ModalID, "New ping group").
		AddLabel("Name", name).
		AddLabel("Description", desc).
		AddLabel("Duration", discord.NewStringSelectMenu(inLength, "How long",
			length("1 hour", "1h"), length("3 hours", "3h"),
			length("Tonight (02:00 New York)", "tonight"), length("24 hours", "24h"),
			opt("Custom (below)", "custom"))).
		AddLabel("Custom duration", discord.NewShortTextInput(inCustom).
			WithPlaceholder("15m to 72h, like 90m").WithMaxLength(16).WithRequired(false))
	// Discord allows five components per modal: the suggested users take the
	// slots select's place, and the group then has no limit.
	if len(p.Users) == 0 {
		return m.AddLabel("Max slots", discord.NewStringSelectMenu(inSlots, "Slots",
			opt("No limit", "0").WithDefault(true), opt("4", "4"), opt("8", "8")))
	}
	menu := discord.NewUserSelectMenu(inUsers, "Nobody is pinged").
		WithMinValues(0).WithMaxValues(25).WithRequired(false)
	for _, u := range p.Users {
		menu.DefaultValues = append(menu.DefaultValues, discord.NewSelectMenuDefaultUser(u))
	}
	return m.AddLabel("Might be interested (not pinged)", menu)
}

// Interested lists the users left in the suggestion select; they are never pinged.
func Interested(data discord.ModalSubmitInteractionData) []snowflake.ID {
	if c, ok := data.UserSelectMenu(inUsers); ok {
		return c.Values
	}
	return nil
}

// Parse reads a submitted modal into a group without Discord IDs.
func Parse(data discord.ModalSubmitInteractionData, now time.Time) (group.Group, error) {
	name, err := group.ValidName(data.Text(inName))
	if err != nil {
		return group.Group{}, err
	}
	ends, err := group.EndsAt(first(data.StringValues(inLength)), data.Text(inCustom), now)
	if err != nil {
		return group.Group{}, err
	}
	slots, _ := strconv.Atoi(first(data.StringValues(inSlots)))
	if slots != 4 && slots != 8 {
		slots = 0
	}
	return group.Group{Name: name, Description: data.Text(inDesc), EndsAt: ends, Slots: slots}, nil
}

func first(v []string) string {
	if len(v) == 0 {
		return ""
	}
	return v[0]
}
