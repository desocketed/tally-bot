package bot

import (
	"testing"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"tally-bot/internal/rules"
)

func TestMissing(t *testing.T) {
	if got := Missing(discord.PermissionAdministrator); got != nil {
		t.Errorf("admin: %v", got)
	}
	all := discord.PermissionManageRoles | discord.PermissionViewChannel | discord.PermissionSendMessages |
		discord.PermissionAddReactions | discord.PermissionReadMessageHistory
	if got := Missing(all); got != nil {
		t.Errorf("all: %v", got)
	}
	got := Missing(all &^ discord.PermissionManageRoles &^ discord.PermissionAddReactions)
	if len(got) != 2 || got[0] != "Manage Roles" || got[1] != "Add Reactions" {
		t.Errorf("got %v", got)
	}
}

func TestCanPost(t *testing.T) {
	const view, send, threads = discord.PermissionViewChannel, discord.PermissionSendMessages, discord.PermissionSendMessagesInThreads
	tests := []struct {
		name   string
		p      discord.Permissions
		thread bool
		want   bool
	}{
		{"both", view | send, false, true},
		{"cannot send", view, false, false},
		{"cannot view", send, false, false},
		{"none", 0, false, false},
		{"thread needs the thread right", view | send, true, false},
		{"thread with it", view | threads, true, true},
		{"thread without view", threads, true, false},
	}
	for _, tc := range tests {
		if got := canPost(tc.p, tc.thread); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

type fakePerms struct {
	mute   map[snowflake.ID]bool
	member discord.Permissions
}

func (f fakePerms) BotCanPost(c snowflake.ID) bool { return !f.mute[c] }
func (f fakePerms) Member(snowflake.ID, discord.Member) (discord.Permissions, bool) {
	return f.member, true
}

func TestMutedChannelIsOffWhateverTheRulesSay(t *testing.T) {
	r, err := rules.Parse([]byte("[server.1]\nping-groups = \"on\"\nmusic = \"beta\"\nhook = \"on\"\n"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := musicBot(t)
	b.SetRules(r, func(c snowflake.ID) (rules.Place, bool) { return rules.Place{Guild: 1, Channel: c}, true })
	b.SetPerms(fakePerms{mute: map[snowflake.ID]bool{10: true}})
	for _, mod := range rules.Modules {
		if b.modeIn(mod, 10).On() {
			t.Errorf("%s on in a channel the bot cannot post in", mod)
		}
	}
	if !b.Allowed(11) || b.Allowed(10) || b.inBeta(10) || !b.inBeta(11) {
		t.Error("the hard off does not reach the gates")
	}
}
