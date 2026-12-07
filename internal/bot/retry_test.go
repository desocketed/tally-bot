package bot

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/disgoorg/disgo/discord"

	"ping-groups/internal/command"
	"ping-groups/internal/group"
	"ping-groups/internal/store"
)

func submit(t *testing.T, name, length, custom, slots string) discord.ModalSubmitInteractionData {
	t.Helper()
	raw := `{"custom_id":"` + command.ModalID + `","components":[
	{"type":18,"component":{"type":4,"custom_id":"name","value":"` + name + `"}},
	{"type":18,"component":{"type":4,"custom_id":"description","value":"fun"}},
	{"type":18,"component":{"type":3,"custom_id":"duration","values":["` + length + `"]}},
	{"type":18,"component":{"type":4,"custom_id":"custom","value":"` + custom + `"}},
	{"type":18,"component":{"type":3,"custom_id":"slots","values":["` + slots + `"]}}]}`
	var d discord.ModalSubmitInteractionData
	if err := json.Unmarshal([]byte(raw), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// reopen is a restart: a new Bot over the same state file and a given clock.
func reopen(t *testing.T, path string, now time.Time) *Bot {
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	return New(&fakeAPI{}, st, clock{now})
}

func TestCreateModalSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.json")
	data := submit(t, "raid", "3h", "", "4") // opened before the restart
	b := reopen(t, path, time.Unix(1000, 0))
	g, err := command.Parse(data, b.clock.Now())
	if err != nil || g.Name != "raid" || g.Slots != 4 {
		t.Fatalf("%+v %v", g, err)
	}
	g.Guild, g.Channel, g.Creator = 5, 6, 1
	if err := b.start(&g); err != nil {
		t.Fatal(err)
	}
	if _, ok := reopen(t, path, time.Unix(1000, 0)).st.Group(g.Role); !ok {
		t.Error("group not persisted")
	}
}

func TestFixItRestoresLastValuesAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.json")
	now := time.Unix(1000, 0)
	b := reopen(t, path, now)
	data := submit(t, "a", "custom", "5m", "8") // name too short
	_, err := command.Parse(data, now)
	if !errors.Is(err, group.ErrName) {
		t.Fatal(err)
	}
	m := b.retry(7, data, err)
	if m.Content != fail(err) || len(m.Components) != 1 {
		t.Fatalf("%q %v", m.Content, m.Components)
	}

	b = reopen(t, path, now.Add(9*time.Minute))
	p, ok := b.prefillOf(7)
	if !ok || p.Name != "a" || p.Desc != "fun" || p.Duration != "custom" || p.Custom != "5m" || p.Slots != "8" {
		t.Fatalf("%+v %v", p, ok)
	}
	var selected []string
	for _, c := range command.Modal(p).Components {
		l, _ := c.(discord.LabelComponent)
		if s, ok := l.Component.(discord.StringSelectMenuComponent); ok {
			for _, o := range s.Options {
				if o.Default {
					selected = append(selected, o.Value)
				}
			}
		}
	}
	if len(selected) != 2 || selected[0] != "custom" || selected[1] != "8" {
		t.Errorf("select defaults = %v", selected)
	}
	if _, ok := b.prefillOf(8); ok {
		t.Error("another user's attempt leaked")
	}
}

func TestFixItExpires(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s.json")
	now := time.Unix(1000, 0)
	b := reopen(t, path, now)
	b.retry(7, submit(t, "a", "1h", "", "0"), group.ErrName)
	b = reopen(t, path, now.Add(store.AttemptTTL+time.Second))
	if _, ok := b.prefillOf(7); ok {
		t.Error("expired attempt offered")
	}
}
