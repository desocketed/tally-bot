package bot

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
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

type noCache struct{}

func (noCache) GuildThread(snowflake.ID) (discord.GuildThread, bool) {
	return discord.GuildThread{}, false
}
func (noCache) Channel(snowflake.ID) (discord.GuildChannel, bool) { return nil, false }

type countAPI struct {
	calls int
	ch    discord.Channel
	err   error
}

func (a *countAPI) GetChannel(snowflake.ID, ...rest.RequestOpt) (discord.Channel, error) {
	a.calls++
	return a.ch, a.err
}

func TestPlacesWarnsOnFailedLookup(t *testing.T) {
	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	defer slog.SetDefault(old)
	now := time.Unix(1000, 0)
	for _, api := range []*countAPI{{err: errors.New("down")}, {ch: discord.DMChannel{}}} {
		buf.Reset()
		loc := places(noCache{}, api, func() time.Time { return now }, time.Minute, 2)
		for range 3 {
			loc(5)
		}
		if n := strings.Count(buf.String(), "channel not located"); n != 1 {
			t.Errorf("%d warnings for 3 failed lookups, want 1 (rate limited): %s", n, buf.String())
		}
	}
}

func TestPlacesNegativeCache(t *testing.T) {
	now := time.Unix(1000, 0)
	clock := func() time.Time { return now }
	tests := []struct {
		name string
		api  *countAPI
	}{
		{"rest error", &countAPI{err: errors.New("down")}},
		{"dm", &countAPI{ch: discord.DMChannel{}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			now = time.Unix(1000, 0)
			loc := places(noCache{}, tt.api, clock, time.Minute, 2)
			for range 4 {
				if _, ok := loc(5); ok {
					t.Fatal("located")
				}
			}
			if tt.api.calls != 1 {
				t.Fatalf("calls within ttl = %d, want 1", tt.api.calls)
			}
			now = now.Add(time.Minute)
			loc(5)
			if tt.api.calls != 2 {
				t.Fatalf("calls after ttl = %d, want 2", tt.api.calls)
			}
			loc(6)
			loc(7)
			loc(8)
			if tt.api.calls != 5 {
				t.Fatalf("calls = %d, want 5", tt.api.calls)
			}
		})
	}
}
