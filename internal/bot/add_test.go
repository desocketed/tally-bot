package bot

import (
	"strings"
	"testing"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/group"
)

func started(t *testing.T, slots int, members ...snowflake.ID) (*Bot, group.Group) {
	b := newBot(t, &fakeAPI{})
	g := group.Group{Guild: 5, Channel: 6, Creator: 1, Slots: slots, Members: members, EndsAt: time.Unix(5000, 0)}
	if err := b.start(&g); err != nil {
		t.Fatal(err)
	}
	g.Members = members
	if err := b.st.PutGroup(g); err != nil {
		t.Fatal(err)
	}
	return b, g
}

func TestAddPermissions(t *testing.T) {
	b, g := started(t, 0, 2)
	for _, c := range []struct {
		who  snowflake.ID
		mod  bool
		want bool
	}{{1, false, true}, {2, false, true}, {3, true, true}, {3, false, false}} {
		got := b.addPeople(g.Role, c.who, c.mod, []snowflake.ID{10}, nil)
		if allowed := got != notAdder; allowed != c.want {
			t.Errorf("%+v: %q", c, got)
		}
		b.st.PutGroup(g)
	}
}

func TestAddJoinsLikeSelfJoin(t *testing.T) {
	api := &fakeAPI{}
	b, g := started(t, 0)
	b.api = api
	ans := b.addPeople(g.Role, 1, false, []snowflake.ID{10, 11}, nil)
	got, _ := b.st.Group(g.Role)
	if len(got.Members) != 2 || !strings.HasPrefix(ans, "Added") || api.updated != 1 {
		t.Errorf("%v %q updated=%d", got.Members, ans, api.updated)
	}
}

func TestAddLimitsBotsAndDuplicates(t *testing.T) {
	b, g := started(t, 2, 10)
	users := []discord.User{{ID: 11, Bot: true}, {ID: 12}, {ID: 13}}
	ans := b.addPeople(g.Role, 1, false, []snowflake.ID{10, 11, 12, 13}, users)
	got, _ := b.st.Group(g.Role)
	if len(got.Members) != 2 || got.Members[1] != 12 || !strings.Contains(ans, "Skipped") {
		t.Errorf("%v %q", got.Members, ans)
	}
	if ans = b.addPeople(g.Role, 1, false, []snowflake.ID{13}, nil); !strings.Contains(ans, "Nobody") {
		t.Errorf("full group: %q", ans)
	}
}

func TestAddToEndedGroup(t *testing.T) {
	b, g := started(t, 0)
	b.Expire(g.Role)
	if ans := b.addPeople(g.Role, 1, false, []snowflake.ID{10}, nil); ans != ended {
		t.Errorf("%q", ans)
	}
}

func TestFreeAndPicker(t *testing.T) {
	if (group.Group{}).Free() != -1 || (group.Group{Slots: 4, Members: []snowflake.ID{1}}).Free() != 3 {
		t.Error("Free")
	}
}
