package card

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/group"
)

func count(c discord.Component) int {
	n := 1
	switch v := c.(type) {
	case discord.ContainerComponent:
		for _, s := range v.Components {
			n += count(s)
		}
	case discord.ActionRowComponent:
		for _, s := range v.Components {
			n += count(s)
		}
	}
	return n
}

func TestLimits(t *testing.T) {
	g := group.Group{Role: 1, Name: strings.Repeat("n", group.NameMax),
		Description: strings.Repeat("d", group.DescriptionMax), EndsAt: time.Now(), Slots: 0}
	for i := range 500 {
		g.Members = append(g.Members, snowflake.ID(1<<60+i))
	}
	for _, ended := range []bool{false, true} {
		c := Build(g, ended)
		if n := count(c); n > MaxComponents {
			t.Errorf("components = %d", n)
		}
		text := 0
		for _, s := range c.Components {
			if td, ok := s.(discord.TextDisplayComponent); ok {
				text += len(td.Content)
			}
		}
		if text > MaxText {
			t.Errorf("text = %d", text)
		}
	}
	if !strings.Contains(members(g), "+480 more") {
		t.Errorf("members = %q", members(g))
	}
}

func TestEndedDisabled(t *testing.T) {
	b, err := json.Marshal(Build(group.Group{Role: 1, Name: "x"}, true))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	if strings.Count(s, `"disabled":true`) != 6 || !strings.Contains(s, "Ended") {
		t.Errorf("ended card = %s", s)
	}
}

func TestSlots(t *testing.T) {
	g := group.Group{Slots: 8, Members: []snowflake.ID{1, 2, 3}}
	if !strings.Contains(members(g), "3/8") {
		t.Errorf("members = %q", members(g))
	}
}
