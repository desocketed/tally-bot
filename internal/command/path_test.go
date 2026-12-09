package command

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/disgoorg/disgo/discord"
)

func TestEntryPointPayload(t *testing.T) {
	raw, err := json.Marshal(EntryPoint())
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"type": float64(4), "name": "launch", "handler": float64(1),
		"description":       "Open Tally settings",
		"contexts":          []any{float64(0), float64(1)},
		"integration_types": []any{float64(0), float64(1)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("payload %s", raw)
	}
}

func TestParsePath(t *testing.T) {
	for in, want := range map[string]Path{
		"":      {Top: "ping"},
		"x":     {Top: "x"},
		"X  y ": {Top: "x", Group: "y"},
	} {
		if got, err := ParsePath(in); err != nil || got != want {
			t.Errorf("ParsePath(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	if _, err := ParsePath("a b c"); err == nil {
		t.Error("three words accepted")
	}
}

func TestPathCommandsAndMatches(t *testing.T) {
	flat, _ := ParsePath("x")
	nested, _ := ParsePath("x y")

	opts := flat.Commands()[0].(discord.SlashCommandCreate).Options
	if _, ok := opts[0].(discord.ApplicationCommandOptionSubCommand); !ok {
		t.Errorf("flat option is %T", opts[0])
	}
	opts = nested.Commands()[0].(discord.SlashCommandCreate).Options
	g, ok := opts[0].(discord.ApplicationCommandOptionSubCommandGroup)
	if !ok || g.Name != "y" || g.Options[0].Name != Create {
		t.Errorf("nested option is %#v", opts[0])
	}

	data := func(raw string) discord.SlashCommandInteractionData {
		var d discord.SlashCommandInteractionData
		if err := json.Unmarshal([]byte(raw), &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	flatData := data(`{"name":"x","options":[{"type":1,"name":"create"}]}`)
	nestedData := data(`{"name":"x","options":[{"type":2,"name":"y","options":[{"type":1,"name":"create"}]}]}`)
	if !flat.Matches(flatData) || flat.Matches(nestedData) {
		t.Error("flat path routing wrong")
	}
	if !nested.Matches(nestedData) || nested.Matches(flatData) {
		t.Error("nested path routing wrong")
	}
}
