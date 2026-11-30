package bot

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/group"
	"ping-groups/internal/scheduler"
	"ping-groups/internal/store"
)

type fakeAPI struct {
	roles      int
	deleteErr  error
	deleted    []snowflake.ID
	updated    int
	nextRoleID snowflake.ID
}

func (f *fakeAPI) GetRoles(snowflake.ID, ...rest.RequestOpt) ([]discord.Role, error) {
	return make([]discord.Role, f.roles), nil
}

func (f *fakeAPI) CreateRole(snowflake.ID, discord.RoleCreate, ...rest.RequestOpt) (*discord.Role, error) {
	f.nextRoleID++
	return &discord.Role{ID: f.nextRoleID}, nil
}

func (f *fakeAPI) DeleteRole(_, role snowflake.ID, _ ...rest.RequestOpt) error {
	f.deleted = append(f.deleted, role)
	return f.deleteErr
}

func (f *fakeAPI) AddMemberRole(_, _, _ snowflake.ID, _ ...rest.RequestOpt) error    { return nil }
func (f *fakeAPI) RemoveMemberRole(_, _, _ snowflake.ID, _ ...rest.RequestOpt) error { return nil }

func (f *fakeAPI) CreateMessage(snowflake.ID, discord.MessageCreate, ...rest.RequestOpt) (*discord.Message, error) {
	return &discord.Message{ID: 99}, nil
}

func (f *fakeAPI) UpdateMessage(_, _ snowflake.ID, _ discord.MessageUpdate, _ ...rest.RequestOpt) (*discord.Message, error) {
	f.updated++
	return &discord.Message{}, nil
}

func (f *fakeAPI) CreateDMChannel(snowflake.ID, ...rest.RequestOpt) (*discord.DMChannel, error) {
	return &discord.DMChannel{}, nil
}

// clock never fires on its own: tests call Expire directly.
type clock struct{ now time.Time }

type nopTimer struct{}

func (nopTimer) Stop() bool                                     { return true }
func (c clock) Now() time.Time                                  { return c.now }
func (c clock) AfterFunc(time.Duration, func()) scheduler.Timer { return nopTimer{} }

func newBot(t *testing.T, api *fakeAPI) *Bot {
	st, err := store.Open(filepath.Join(t.TempDir(), "s.json"))
	if err != nil {
		t.Fatal(err)
	}
	return New(api, st, clock{time.Unix(1000, 0)})
}

func TestStartAndExpire(t *testing.T) {
	api := &fakeAPI{}
	b := newBot(t, api)
	g := group.Group{Guild: 5, Channel: 6, Name: "raid", EndsAt: time.Unix(5000, 0)}
	if err := b.start(&g); err != nil {
		t.Fatal(err)
	}
	if g.Role != 1 || g.Message != 99 || b.sched.Len() != 1 {
		t.Fatalf("started %+v, timers %d", g, b.sched.Len())
	}
	b.Expire(g.Role)
	b.Expire(g.Role)
	if len(api.deleted) != 1 || api.updated != 1 || len(b.st.Roles()) != 0 || b.sched.Len() != 0 {
		t.Errorf("expire not idempotent: deleted=%v updated=%d", api.deleted, api.updated)
	}
}

func TestExpireKeepsRoleOnFailure(t *testing.T) {
	api := &fakeAPI{}
	b := newBot(t, api)
	g := group.Group{Guild: 5, EndsAt: time.Unix(5000, 0)}
	if err := b.start(&g); err != nil {
		t.Fatal(err)
	}
	api.deleteErr = errors.New("boom")
	b.Expire(g.Role)
	if _, ok := b.st.Group(g.Role); ok {
		t.Error("group survived expiry")
	}
	if _, ok := b.st.Roles()[g.Role]; !ok {
		t.Error("role forgotten before it was deleted")
	}
}

func TestRoleHeadroom(t *testing.T) {
	b := newBot(t, &fakeAPI{roles: RoleHeadroom})
	if err := b.start(&group.Group{Guild: 5}); !errors.Is(err, errRoleCap) {
		t.Errorf("err = %v", err)
	}
}

func TestGate(t *testing.T) {
	b := New(&fakeAPI{}, nil, nil)
	var replies []discord.MessageCreate
	reply := func(m discord.MessageCreate, _ ...rest.RequestOpt) error {
		replies = append(replies, m)
		return nil
	}
	if !b.gate(5, reply) || len(replies) != 0 {
		t.Fatal("unrestricted bot gated")
	}
	b.Restrict(10, 11)
	if !b.gate(11, reply) || len(replies) != 0 {
		t.Fatal("allowed thread gated")
	}
	if b.gate(5, reply) || len(replies) != 1 || replies[0].Flags != discord.MessageFlagEphemeral {
		t.Fatalf("outside thread: %+v", replies)
	}
}

func TestCanEnd(t *testing.T) {
	g := group.Group{Creator: 1}
	if !CanEnd(g, 1, 0) || CanEnd(g, 2, 0) || !CanEnd(g, 2, discord.PermissionManageMessages) {
		t.Error("CanEnd rules")
	}
}

func TestShort(t *testing.T) {
	if short(15*time.Minute) != "15m" || short(time.Hour) != "1h" {
		t.Error(short(15*time.Minute), short(time.Hour))
	}
}
