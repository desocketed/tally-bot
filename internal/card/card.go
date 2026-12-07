// Package card renders a group as its Components V2 card.
package card

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/disgoorg/disgo/discord"

	"ping-groups/internal/button"
	"ping-groups/internal/group"
)

// Discord's verified limits for one V2 message.
const (
	MaxComponents = 40
	MaxText       = 4000
	shownMembers  = 20
	accent        = 0x5865F2
	grey          = 0x80848E
)

// Build is the card for g; ended greys it out and disables every control.
func Build(g group.Group, ended bool) discord.ContainerComponent {
	title := "## " + g.Name
	if g.Description != "" {
		title += "\n" + g.Description
	}
	ends := "Ends " + discord.FormattedTimestampMention(g.EndsAt.Unix(), discord.TimestampStyleRelative)
	color := accent
	if ended {
		ends, color = "**Ended**", grey
	}

	remind := discord.NewStringSelectMenu(button.ID(button.Remind, g.Role), "Remind me")
	for _, l := range button.Leads {
		remind = remind.AddOptions(discord.NewStringSelectMenuOption(l.Label, l.Lead.String()))
	}

	return discord.NewContainer(
		discord.NewTextDisplay(title),
		discord.NewTextDisplay(ends),
		discord.NewSmallSeparator(),
		discord.NewTextDisplay(members(g)),
		discord.NewActionRow(
			discord.NewSuccessButton("Join", button.ID(button.Join, g.Role)).WithDisabled(ended),
			discord.NewSecondaryButton("Leave", button.ID(button.Leave, g.Role)).WithDisabled(ended),
			discord.NewSecondaryButton("Add people", button.ID(button.Add, g.Role)).WithDisabled(ended),
			discord.NewPrimaryButton("Ping now", button.ID(button.Ping, g.Role)).WithDisabled(ended),
			discord.NewDangerButton("End", button.ID(button.End, g.Role)).WithDisabled(ended),
		),
		discord.NewActionRow(remind.WithDisabled(ended)),
	).WithAccentColor(color)
}

func members(g group.Group) string {
	count := strconv.Itoa(len(g.Members))
	if g.Slots > 0 {
		count = fmt.Sprintf("%d/%d", len(g.Members), g.Slots)
	}
	if len(g.Members) == 0 {
		return "**Members** " + count + "\nNobody yet."
	}
	shown := g.Members[:min(len(g.Members), shownMembers)]
	names := make([]string, len(shown))
	for i, m := range shown {
		names[i] = discord.UserMention(m)
	}
	line := strings.Join(names, " ")
	if rest := len(g.Members) - len(shown); rest > 0 {
		line += fmt.Sprintf(" +%d more", rest)
	}
	return "**Members** " + count + "\n" + line
}

// Create and Update wrap the card in a V2 message.
func Create(g group.Group) discord.MessageCreate {
	return discord.NewMessageCreateV2(Build(g, false)).
		WithAllowedMentions(&discord.AllowedMentions{Parse: []discord.AllowedMentionType{}})
}

func Update(g group.Group, ended bool) discord.MessageUpdate {
	return discord.NewMessageUpdateV2(Build(g, ended)).
		WithAllowedMentions(&discord.AllowedMentions{Parse: []discord.AllowedMentionType{}})
}
