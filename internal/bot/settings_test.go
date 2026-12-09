package bot

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/rules"
)

const manageChannels, manageServer = discord.PermissionManageChannels, discord.PermissionManageGuild

func TestSettingsAsk(t *testing.T) {
	const self = 42
	tests := map[string]bool{
		"<@42> settings":     true,
		"<@!42> Settings ":   true,
		"settings <@42>":     true,
		"<@42>":              false,
		"<@42> settings now": false,
		"settings":           false,
		"<@43> settings":     false,
		"<@42> setting":      false,
	}
	for in, want := range tests {
		if got := settingsAsk(in, self); got != want {
			t.Errorf("%q: %v, want %v", in, got, want)
		}
	}
}

func TestCanEdit(t *testing.T) {
	tests := []struct {
		name  string
		scope settingsScopeName
		perms discord.Permissions
		want  bool
	}{
		{"nothing, channel", scopeChannel, 0, false},
		{"nothing, server", scopeServer, 0, false},
		{"manage channels, channel", scopeChannel, manageChannels, true},
		{"manage channels, thread", scopeThread, manageChannels, true},
		{"manage channels, server", scopeServer, manageChannels, false},
		{"manage server, server", scopeServer, manageServer, true},
		{"manage server, channel", scopeChannel, manageServer, true},
		{"admin, server", scopeServer, discord.PermissionAdministrator, true},
		{"manage messages only", scopeChannel, discord.PermissionManageMessages, false},
	}
	for _, tc := range tests {
		if got := canEdit(tc.scope, tc.perms); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestTarget(t *testing.T) {
	ch := rules.Place{Guild: 1, Channel: 10}
	th := rules.Place{Guild: 1, Channel: 11, Parent: 10}
	tests := []struct {
		scope settingsScopeName
		p     rules.Place
		kind  rules.Kind
		id    uint64
		ok    bool
	}{
		{scopeServer, ch, rules.Server, 1, true},
		{scopeChannel, ch, rules.Channel, 10, true},
		{scopeThread, ch, 0, 0, false},
		{scopeThread, th, rules.Channel, 11, true},
		{scopeChannel, th, rules.Channel, 10, true},
		{"bogus", ch, 0, 0, false},
	}
	for _, tc := range tests {
		k, id, ok := target(tc.scope, tc.p)
		if ok != tc.ok || (ok && (k != tc.kind || uint64(id) != tc.id)) {
			t.Errorf("%s at %+v: %v %d %v", tc.scope, tc.p, k, id, ok)
		}
	}
}

func settingsBot(t *testing.T, file string) (*Bot, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rules.toml")
	if err := os.WriteFile(path, []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := rules.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := musicBot(t)
	b.SetRules(r, nil)
	b.SetRulesFile(path)
	return b, path
}

func TestLaunchPanel(t *testing.T) {
	b, _ := settingsBot(t, "[server.1]\nping-groups = \"on\"\n")
	where := map[snowflake.ID]rules.Place{
		10: {Guild: 1, Channel: 10},
		11: {Guild: 1, Channel: 11, Parent: 10},
	}
	b.locate = func(c snowflake.ID) (rules.Place, bool) { p, ok := where[c]; return p, ok }

	m := b.launchPanel(manageServer, 10)
	if m.Flags&discord.MessageFlagEphemeral == 0 || len(m.Components) == 0 || !strings.Contains(m.Content, "this channel") {
		t.Errorf("channel panel: %+v", m)
	}
	if m := b.launchPanel(manageChannels, 11); len(m.Components) == 0 || !strings.Contains(m.Content, "this thread") {
		t.Errorf("thread panel: %q", m.Content)
	}
	for name, m := range map[string]discord.MessageCreate{
		"no permission": b.launchPanel(0, 10),
		"unknown place": b.launchPanel(manageServer, 99),
	} {
		if len(m.Components) != 0 || m.Flags&discord.MessageFlagEphemeral == 0 || m.Content == "" {
			t.Errorf("%s: want a private refusal, got %+v", name, m)
		}
	}
	b.rulesPath = ""
	if m := b.launchPanel(manageServer, 10); len(m.Components) != 0 {
		t.Error("panel shown with settings off")
	}
}

func TestChangeWritesFileAndSwapsRules(t *testing.T) {
	b, path := settingsBot(t, "[server.1]\nping-groups = \"on\"\n")
	p := rules.Place{Guild: 1, Channel: 10}
	refusal, err := b.change(manageChannels, p, scopeChannel, rules.Music, "beta")
	if refusal != "" || err != nil {
		t.Fatalf("refusal %q err %v", refusal, err)
	}
	onDisk, err := rules.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for name, r := range map[string]*rules.Rules{"file": onDisk, "memory": b.rules.Load()} {
		if m, ok := r.Own(rules.Channel, 10, rules.Music); !ok || m != rules.Beta {
			t.Errorf("%s: music not beta in the channel", name)
		}
		if m, ok := r.Own(rules.Server, 1, rules.PingGroups); !ok || m != rules.Stable {
			t.Errorf("%s: the other rule was lost", name)
		}
	}
	// Inherit removes the rule again.
	if refusal, err := b.change(manageChannels, p, scopeChannel, rules.Music, inherit); refusal != "" || err != nil {
		t.Fatalf("inherit: %q %v", refusal, err)
	}
	if onDisk, _ = rules.Load(path); onDisk != nil {
		if _, ok := onDisk.Own(rules.Channel, 10, rules.Music); ok {
			t.Error("inherit left a rule")
		}
	}
}

func TestChangeChecksPermissionEveryTime(t *testing.T) {
	b, path := settingsBot(t, "")
	p := rules.Place{Guild: 1, Channel: 10}
	before, _ := os.ReadFile(path)
	for _, tc := range []struct {
		scope settingsScopeName
		perms discord.Permissions
	}{
		{scopeChannel, 0},
		{scopeServer, manageChannels},
		{scopeServer, 0},
	} {
		refusal, err := b.change(tc.perms, p, tc.scope, rules.Hook, "on")
		if refusal == "" || err != nil {
			t.Errorf("%s with %v: refusal %q err %v", tc.scope, tc.perms, refusal, err)
		}
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("a refused change wrote the file")
	}
	if refusal, err := b.change(manageServer, p, scopeServer, rules.Hook, "on"); refusal != "" || err != nil {
		t.Errorf("manage server refused: %q %v", refusal, err)
	}
}

func TestChangeRejectsBadInput(t *testing.T) {
	b, path := settingsBot(t, "")
	p := rules.Place{Guild: 1, Channel: 10}
	before, _ := os.ReadFile(path)
	for _, tc := range []struct {
		scope settingsScopeName
		mod   rules.Module
		value string
	}{
		{scopeChannel, "nope", "on"},
		{scopeChannel, rules.Hook, "beta"},
		{scopeChannel, rules.Music, "on"},
		{scopeThread, rules.Hook, "on"}, // not in a thread
		{"bogus", rules.Hook, "on"},
	} {
		if refusal, err := b.change(manageServer, p, tc.scope, tc.mod, tc.value); err == nil {
			t.Errorf("%+v accepted (refusal %q)", tc, refusal)
		}
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("bad input wrote the file")
	}
}

func TestChangeKeepsAHandEditThatDoesNotParse(t *testing.T) {
	b, path := settingsBot(t, "")
	if err := os.WriteFile(path, []byte("[server.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := b.change(manageServer, rules.Place{Guild: 1, Channel: 10}, scopeServer, rules.Hook, "on"); err == nil {
		t.Fatal("overwrote a broken file")
	}
	if got, _ := os.ReadFile(path); string(got) != "[server.1\n" {
		t.Fatalf("file changed: %q", got)
	}
}

func TestChangeOffWithoutFile(t *testing.T) {
	b, _ := musicBot(t)
	if _, err := b.change(manageServer, rules.Place{Guild: 1, Channel: 10}, scopeServer, rules.Hook, "on"); err == nil {
		t.Fatal("changed with no rules file")
	}
}

// selected maps each select's custom id to the value flagged default.
func selected(rows []discord.LayoutComponent) map[string]string {
	out := map[string]string{}
	for _, row := range rows {
		for _, c := range row.(discord.ActionRowComponent).Components {
			menu := c.(discord.StringSelectMenuComponent)
			for _, o := range menu.Options {
				if o.Default {
					out[menu.CustomID] = o.Value
				}
			}
		}
	}
	return out
}

func TestPanelStateMapping(t *testing.T) {
	r, err := rules.Parse([]byte(`
[server.1]
ping-groups = "on"
music = "stable"

[channel.10]
music = "beta"
hook = "off"
`))
	if err != nil {
		t.Fatal(err)
	}
	ch := rules.Place{Guild: 1, Channel: 10}
	th := rules.Place{Guild: 1, Channel: 11, Parent: 10}
	tests := []struct {
		name  string
		p     rules.Place
		scope settingsScopeName
		want  map[string]string
	}{
		{"channel", ch, scopeChannel, map[string]string{
			"st:scope": "channel", "st:m:channel:ping-groups": "inherit", "st:m:channel:music": "beta",
			"st:m:channel:hook": "off", "st:m:channel:suggestions": "inherit"}},
		{"server", ch, scopeServer, map[string]string{
			"st:scope": "server", "st:m:server:ping-groups": "on", "st:m:server:music": "stable",
			"st:m:server:hook": "off", "st:m:server:suggestions": "off"}},
		{"thread inherits", th, scopeThread, map[string]string{
			"st:scope": "thread", "st:m:thread:ping-groups": "inherit", "st:m:thread:music": "inherit",
			"st:m:thread:hook": "inherit", "st:m:thread:suggestions": "inherit"}},
		{"parent seen from a thread", th, scopeChannel, map[string]string{
			"st:scope": "channel", "st:m:channel:ping-groups": "inherit", "st:m:channel:music": "beta",
			"st:m:channel:hook": "off", "st:m:channel:suggestions": "inherit"}},
	}
	for _, tc := range tests {
		_, rows := panelFor(r, tc.p, tc.scope, "")
		if len(rows) != 1+len(rules.Modules) || len(rows) > 5 {
			t.Fatalf("%s: %d rows", tc.name, len(rows))
		}
		got := selected(rows)
		for k, v := range tc.want {
			if got[k] != v {
				t.Errorf("%s: %s = %q, want %q", tc.name, k, got[k], v)
			}
		}
		if len(got) != len(tc.want) {
			t.Errorf("%s: got %v", tc.name, got)
		}
	}
}

func TestPanelOffersTheRightChoices(t *testing.T) {
	_, rows := panelFor(nil, rules.Place{Guild: 1, Channel: 10}, scopeServer, "")
	values := map[string][]string{}
	for _, row := range rows {
		for _, c := range row.(discord.ActionRowComponent).Components {
			menu := c.(discord.StringSelectMenuComponent)
			for _, o := range menu.Options {
				values[menu.CustomID] = append(values[menu.CustomID], o.Value)
			}
		}
	}
	if got := values["st:m:server:music"]; len(got) != 3 || got[0] != "stable" || got[1] != "beta" || got[2] != "off" {
		t.Errorf("music: %v", got)
	}
	if got := values["st:m:server:hook"]; len(got) != 2 {
		t.Errorf("hook on a server (no inherit): %v", got)
	}
	if got := values["st:scope"]; len(got) != 2 {
		t.Errorf("scopes outside a thread: %v", got)
	}
}
