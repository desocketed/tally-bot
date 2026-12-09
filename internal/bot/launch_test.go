package bot

import (
	"fmt"
	"strings"
	"testing"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/rules"
)

type fakeDir struct {
	guilds []GuildInfo
	chans  map[snowflake.ID][]ChannelInfo
	perms  map[[2]snowflake.ID]discord.Permissions // {guild, user}
}

func (f fakeDir) Guilds() []GuildInfo                   { return f.guilds }
func (f fakeDir) Channels(g snowflake.ID) []ChannelInfo { return f.chans[g] }
func (f fakeDir) MemberPerms(g, u snowflake.ID) (discord.Permissions, bool) {
	p, ok := f.perms[[2]snowflake.ID{g, u}]
	return p, ok
}

const user = snowflake.ID(500)

type fakeREST struct {
	member *discord.Member
	owner  snowflake.ID
	roles  []discord.Role
}

func (f fakeREST) GetMember(g, u snowflake.ID, _ ...rest.RequestOpt) (*discord.Member, error) {
	return f.member, nil
}
func (f fakeREST) GetGuild(g snowflake.ID, _ bool, _ ...rest.RequestOpt) (*discord.RestGuild, error) {
	return &discord.RestGuild{Guild: discord.Guild{OwnerID: f.owner}}, nil
}
func (f fakeREST) GetRoles(g snowflake.ID, _ ...rest.RequestOpt) ([]discord.Role, error) {
	return f.roles, nil
}

// emptyCache is a gateway cache that knows no guild, role or member.
type emptyCache struct{ DirCache }

func (emptyCache) Guild(snowflake.ID) (discord.CacheGuild, bool) { return discord.CacheGuild{}, false }

func TestMemberPermsWithEmptyCache(t *testing.T) {
	const g = snowflake.ID(7)
	m := &discord.Member{User: discord.User{ID: user}, RoleIDs: []snowflake.ID{9}}
	all := func(p discord.Permissions) bool { return p == discord.PermissionsAll }
	cases := []struct {
		name string
		api  fakeREST
		want func(discord.Permissions) bool
	}{
		{"owner without roles", fakeREST{member: &discord.Member{User: discord.User{ID: user}}, owner: user}, all},
		{"administrator role", fakeREST{member: m, roles: []discord.Role{{ID: 9, Permissions: discord.PermissionAdministrator}}}, all},
		{"role permissions add up", fakeREST{member: m, roles: []discord.Role{
			{ID: g, Permissions: discord.PermissionViewChannel},
			{ID: 9, Permissions: discord.PermissionManageChannels},
		}}, func(p discord.Permissions) bool {
			return p.Has(discord.PermissionManageChannels) && p.Has(discord.PermissionViewChannel) && !p.Has(discord.PermissionManageGuild)
		}},
	}
	for _, c := range cases {
		p, ok := CacheDirectory(emptyCache{}, c.api).MemberPerms(g, user)
		if !ok || !c.want(p) {
			t.Errorf("%s: perms %v ok %v", c.name, p, ok)
		}
	}
}

func launchBot(t *testing.T, d Directory) *Bot {
	t.Helper()
	b, _ := settingsBot(t, "[server.1]\nping-groups = \"on\"\n")
	where := map[snowflake.ID]rules.Place{
		10: {Guild: 1, Channel: 10},
		11: {Guild: 1, Channel: 11, Parent: 10},
		20: {Guild: 2, Channel: 20},
	}
	b.locate = func(c snowflake.ID) (rules.Place, bool) { p, ok := where[c]; return p, ok }
	b.SetDirectory(d)
	return b
}

func options(rows []discord.LayoutComponent) []discord.StringSelectMenuOption {
	return rows[0].(discord.ActionRowComponent).Components[0].(discord.StringSelectMenuComponent).Options
}

func TestSplitAt(t *testing.T) {
	base, g, c, ok := splitAt("st:m:channel:music" + atSuffix(1, 10))
	if base != "st:m:channel:music" || g != 1 || c != 10 || !ok {
		t.Errorf("%q %d %d %v", base, g, c, ok)
	}
	for _, id := range []string{"st:open", "st:scope@x:1", "st:scope@0:1", "st:scope@1"} {
		if _, _, _, ok := splitAt(id); ok {
			t.Errorf("%q parsed as remote", id)
		}
	}
}

func TestServerPickerListsOnlyManageableServers(t *testing.T) {
	d := fakeDir{
		guilds: []GuildInfo{{1, "Zed"}, {2, "alpha"}, {3, "Nope"}, {4, "Channels"}},
		perms: map[[2]snowflake.ID]discord.Permissions{
			{1, user}: manageServer, {2, user}: manageChannels, {3, user}: 0, // 5 is unknown
			{4, user}: discord.PermissionManageChannels,
		},
	}
	b := launchBot(t, d)
	var got []string
	for _, o := range options(b.serverPicker(user).Components) {
		got = append(got, o.Label)
	}
	if strings.Join(got, ",") != "alpha,Channels,Zed" {
		t.Errorf("servers %v", got)
	}
	if m := b.serverPicker(999); len(m.Components) != 0 || m.Content == "" {
		t.Errorf("a stranger got %+v", m)
	}
	b.dir = nil
	if m := b.serverPicker(user); len(m.Components) != 0 {
		t.Error("picker shown with no directory")
	}
}

func TestServerPickerIsCapped(t *testing.T) {
	d := fakeDir{perms: map[[2]snowflake.ID]discord.Permissions{}}
	for i := 1; i <= 40; i++ {
		id := snowflake.ID(100 + i)
		d.guilds = append(d.guilds, GuildInfo{id, fmt.Sprintf("g%02d", i)})
		d.perms[[2]snowflake.ID{id, user}] = manageServer
	}
	if n := len(options(launchBot(t, d).serverPicker(user).Components)); n != selectCap {
		t.Errorf("%d options", n)
	}
}

func TestWherePicker(t *testing.T) {
	d := fakeDir{
		guilds: []GuildInfo{{1, "One"}, {2, "Two"}},
		chans: map[snowflake.ID][]ChannelInfo{1: {
			{ID: 11, Name: "talk", Thread: true}, {ID: 10, Name: "general"}}},
		perms: map[[2]snowflake.ID]discord.Permissions{
			{1, user}: manageServer, {2, user}: manageChannels, {1, 600}: manageChannels},
	}
	b := launchBot(t, d)
	_, rows, refusal := b.wherePicker(user, 1)
	var got []string
	for _, o := range options(rows) {
		got = append(got, o.Label+"="+o.Value)
	}
	if refusal != "" || strings.Join(got, ",") != "Whole server=0,#general=10,talk (thread)=11" {
		t.Errorf("%q %v", refusal, got)
	}
	// Manage Channels alone has no whole-server option.
	_, rows, _ = b.wherePicker(600, 1)
	if o := options(rows); len(o) != 2 || o[0].Value != "10" {
		t.Errorf("channel-only options %+v", o)
	}
	for name, tc := range map[string]struct{ user, guild snowflake.ID }{
		"not a member":  {999, 1},
		"bot not there": {user, 7},
		"no channels":   {user, 2}, // manages channels but sees none
	} {
		if _, _, refusal := b.wherePicker(tc.user, tc.guild); refusal == "" {
			t.Errorf("%s: no refusal", name)
		}
	}
}

func TestWherePickerIsCapped(t *testing.T) {
	d := fakeDir{
		guilds: []GuildInfo{{1, "One"}},
		chans:  map[snowflake.ID][]ChannelInfo{},
		perms:  map[[2]snowflake.ID]discord.Permissions{{1, user}: manageServer},
	}
	for i := 0; i < 60; i++ {
		d.chans[1] = append(d.chans[1], ChannelInfo{ID: snowflake.ID(1000 + i), Name: fmt.Sprint("c", i)})
	}
	_, rows, _ := launchBot(t, d).wherePicker(user, 1)
	if n := len(options(rows)); n != selectCap {
		t.Errorf("%d options", n)
	}
}

func TestRemotePlaceChecksEveryStep(t *testing.T) {
	d := fakeDir{
		guilds: []GuildInfo{{1, "One"}, {2, "Two"}},
		chans:  map[snowflake.ID][]ChannelInfo{1: {{ID: 10, Name: "g"}, {ID: 11, Name: "t", Thread: true}}, 2: {{ID: 20, Name: "x"}}},
		perms:  map[[2]snowflake.ID]discord.Permissions{{1, user}: manageChannels, {2, 600}: manageServer},
	}
	b := launchBot(t, d)
	if p, perms, ok := b.remotePlace(user, 1, 11); !ok || p.Parent != 10 || !canEdit(scopeThread, perms) {
		t.Errorf("thread: %+v %v", p, ok)
	}
	if p, _, ok := b.remotePlace(user, 1, 0); !ok || p != (rules.Place{Guild: 1}) {
		t.Errorf("server: %+v %v", p, ok)
	}
	for name, tc := range map[string]struct{ user, guild, channel snowflake.ID }{
		"a server the member cannot manage": {user, 2, 20},
		"a stranger":                        {999, 1, 10},
		"a channel of another server":       {user, 1, 20},
		"a channel the bot cannot see":      {user, 1, 12},
		"an unknown server":                 {user, 9, 0},
	} {
		if _, _, ok := b.remotePlace(tc.user, tc.guild, tc.channel); ok {
			t.Errorf("%s allowed", name)
		}
	}
	b.rulesPath = ""
	if _, _, ok := b.remotePlace(user, 1, 10); ok {
		t.Error("allowed with settings off")
	}
}

// A panel opened from the DM carries its place in every id, and a server-only
// panel offers just the server scope.
func TestRemotePanelIDs(t *testing.T) {
	r, err := rules.Parse([]byte("[server.1]\nping-groups = \"on\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	at := atSuffix(1, 0)
	_, rows := panelFor(r, rules.Place{Guild: 1}, firstScope(rules.Place{Guild: 1}), at)
	if o := options(rows); len(o) != 1 || o[0].Value != "server" {
		t.Errorf("scopes %+v", o)
	}
	for _, row := range rows {
		id := row.(discord.ActionRowComponent).Components[0].(discord.StringSelectMenuComponent).CustomID
		if _, g, c, ok := splitAt(id); !ok || g != 1 || c != 0 {
			t.Errorf("id %q carries no place", id)
		}
	}
	if firstScope(rules.Place{Guild: 1, Channel: 11, Parent: 10}) != scopeThread ||
		firstScope(rules.Place{Guild: 1, Channel: 10}) != scopeChannel {
		t.Error("firstScope")
	}
}
