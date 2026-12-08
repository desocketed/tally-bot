package bot

import (
	"testing"

	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/rules"
)

func TestRulesDecideModules(t *testing.T) {
	r, err := rules.Parse([]byte(`
[server.1]
ping-groups = "on"

[channel.10]
music = "beta"

[channel.11]
music = "stable"
`))
	if err != nil {
		t.Fatal(err)
	}
	const thread, stranger = 12, 13
	b, _ := musicBot(t)
	b.SetRules(r, func(c snowflake.ID) (rules.Place, bool) {
		switch c {
		case 10, 11:
			return rules.Place{Guild: 1, Channel: c}, true
		case thread:
			return rules.Place{Guild: 1, Channel: c, Parent: 10}, true
		case stranger:
			return rules.Place{Guild: 2, Channel: c}, true
		}
		return rules.Place{}, false // not locatable
	})
	tests := []struct {
		channel snowflake.ID
		mod     rules.Module
		want    rules.Mode
	}{
		{10, rules.PingGroups, rules.Stable},
		{10, rules.Music, rules.Beta},
		{11, rules.Music, rules.Stable},
		{thread, rules.Music, rules.Beta},
		{stranger, rules.PingGroups, rules.Off},
		{99, rules.PingGroups, rules.Off},
		{10, rules.Hook, rules.Off},
	}
	for _, tc := range tests {
		if got := b.modeIn(tc.mod, tc.channel); got != tc.want {
			t.Errorf("%s in %d: %v, want %v", tc.mod, tc.channel, got, tc.want)
		}
	}
	if !b.Allowed(10) || b.Allowed(stranger) {
		t.Error("ping groups gate ignores the rules")
	}
	if !b.inBeta(10) || b.inBeta(11) {
		t.Error("beta ignores the rules")
	}
	if got := len(b.Modules()); got != len(rules.Modules) {
		t.Errorf("%d modules, want %d", got, len(rules.Modules))
	}
}
