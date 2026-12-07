package command

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/disgoorg/disgo/discord"
)

// payload builds a modal submit the way Discord sends it: every field in a label.
func payload(t *testing.T, length string) discord.ModalSubmitInteractionData {
	t.Helper()
	raw := `{"custom_id":"x","components":[
	{"type":18,"component":{"type":4,"custom_id":"` + inName + `","value":"raid"}},
	{"type":18,"component":{"type":4,"custom_id":"` + inDesc + `","value":""}},
	{"type":18,"component":{"type":3,"custom_id":"` + inLength + `","values":["` + length + `"]}},
	{"type":18,"component":{"type":4,"custom_id":"` + inCustom + `","value":""}},
	{"type":18,"component":{"type":3,"custom_id":"` + inSlots + `","values":["0"]}}]}`
	var d discord.ModalSubmitInteractionData
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestEveryOfferedDurationParses(t *testing.T) {
	found := 0
	for _, c := range Modal(nil).Components {
		l, ok := c.(discord.LabelComponent)
		if !ok {
			continue
		}
		s, ok := l.Component.(discord.StringSelectMenuComponent)
		if !ok || s.CustomID != inLength {
			continue
		}
		for _, o := range s.Options {
			found++
			if o.Value == "custom" {
				continue // needs the text field, covered by group tests
			}
			if _, err := Parse(payload(t, o.Value), time.Now()); err != nil {
				t.Errorf("choice %q (%s): %v", o.Value, o.Label, err)
			}
		}
	}
	if found == 0 {
		t.Fatal("no duration options found")
	}
}
