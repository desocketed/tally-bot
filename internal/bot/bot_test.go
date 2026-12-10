package bot

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"tally-bot/internal/group"
	"tally-bot/internal/scheduler"
	"tally-bot/internal/store"
	"tally-bot/internal/suggest"
)

type fakeAPI struct {
	roles      int
	deleteErr  error
	deleted    []snowflake.ID
	updated    int
	nextRoleID snowflake.ID
	created    []string          // role names
	history    []discord.Message // newest first, like Discord
	historyErr error
	sent       []sent
	answers    []discord.MessageUpdate // interaction responses edited
}

type sent struct {
	channel snowflake.ID
	msg     discord.MessageCreate
}

func (f *fakeAPI) GetRoles(snowflake.ID, ...rest.RequestOpt) ([]discord.Role, error) {
	return make([]discord.Role, f.roles), nil
}

func (f *fakeAPI) CreateRole(_ snowflake.ID, r discord.RoleCreate, _ ...rest.RequestOpt) (*discord.Role, error) {
	f.created = append(f.created, r.Name)
	f.nextRoleID++
	return &discord.Role{ID: f.nextRoleID}, nil
}

func (f *fakeAPI) DeleteRole(_, role snowflake.ID, _ ...rest.RequestOpt) error {
	f.deleted = append(f.deleted, role)
	return f.deleteErr
}

func (f *fakeAPI) AddMemberRole(_, _, _ snowflake.ID, _ ...rest.RequestOpt) error    { return nil }
func (f *fakeAPI) RemoveMemberRole(_, _, _ snowflake.ID, _ ...rest.RequestOpt) error { return nil }

func (f *fakeAPI) CreateMessage(channel snowflake.ID, m discord.MessageCreate, _ ...rest.RequestOpt) (*discord.Message, error) {
	f.sent = append(f.sent, sent{channel, m})
	return &discord.Message{ID: 99}, nil
}

func (f *fakeAPI) UpdateMessage(_, _ snowflake.ID, _ discord.MessageUpdate, _ ...rest.RequestOpt) (*discord.Message, error) {
	f.updated++
	return &discord.Message{}, nil
}

func (f *fakeAPI) UpdateInteractionResponse(_ snowflake.ID, _ string, m discord.MessageUpdate, _ ...rest.RequestOpt) (*discord.Message, error) {
	f.answers = append(f.answers, m)
	return &discord.Message{}, nil
}

func (f *fakeAPI) GetMessages(_, _, _, _ snowflake.ID, _ int, _ ...rest.RequestOpt) ([]discord.Message, error) {
	return f.history, f.historyErr
}

func (f *fakeAPI) SendTyping(snowflake.ID, ...rest.RequestOpt) error { return nil }

func (f *fakeAPI) GetAuditLog(_, _ snowflake.ID, _ discord.AuditLogEvent, _, _ snowflake.ID, _ int, _ ...rest.RequestOpt) (*discord.AuditLog, error) {
	return &discord.AuditLog{}, nil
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
	if len(api.created) != 1 || api.created[0] != "⏳ raid" {
		t.Errorf("role names = %q", api.created)
	}
	if r := b.st.Roles()[g.Role]; r.Guild != 5 || !r.Expires.Equal(g.EndsAt) {
		t.Errorf("stored role = %+v", r)
	}
	b.Expire(g.Role)
	b.Expire(g.Role)
	if len(api.deleted) != 1 || api.updated != 1 || len(b.st.Roles()) != 0 || b.sched.Len() != 0 {
		t.Errorf("expire not idempotent: deleted=%v updated=%d", api.deleted, api.updated)
	}
}

func TestSweepEndsOverdueGroups(t *testing.T) {
	api := &fakeAPI{}
	b := newBot(t, api)
	late := group.Group{Guild: 5, Channel: 6, Name: "late", EndsAt: time.Unix(500, 0)}
	live := group.Group{Guild: 5, Channel: 6, Name: "live", EndsAt: time.Unix(5000, 0)}
	for _, g := range []*group.Group{&late, &live} {
		if err := b.start(g); err != nil {
			t.Fatal(err)
		}
	}
	b.Sweep(0, 5)
	if len(api.deleted) != 1 || api.deleted[0] != late.Role {
		t.Errorf("deleted = %v", api.deleted)
	}
	if _, ok := b.st.Group(live.Role); !ok {
		t.Error("live group ended")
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

type fakeSuggester struct {
	got []suggest.Message
	res suggest.Result
	err error
}

func (f *fakeSuggester) Suggest(_ context.Context, m []suggest.Message) (suggest.Result, error) {
	f.got = m
	return f.res, f.err
}

func TestPrefill(t *testing.T) {
	api := &fakeAPI{history: []discord.Message{
		{Content: "newer", Author: discord.User{ID: 2}},
		{Content: "", Author: discord.User{ID: 3}},
		{Content: "older", Author: discord.User{ID: 1}},
	}}
	b := newBot(t, api)
	if b.prefill(7) != nil {
		t.Fatal("prefill without suggester")
	}
	sg := &fakeSuggester{res: suggest.Result{Name: "movie", Duration: "3h", Users: []snowflake.ID{1}}}
	b.EnableSuggest(sg, suggest.NewBuffer(5), 25)

	p := b.prefill(7) // empty buffer: one history fetch, oldest first
	if p == nil || p.Name != "movie" || p.Duration != "3h" || len(sg.got) != 2 || sg.got[0].Text != "older" {
		t.Fatalf("%+v %+v", p, sg.got)
	}
	api.history, api.historyErr = nil, errors.New("must not refetch")
	if b.prefill(7) == nil {
		t.Fatal("buffer ignored")
	}
	sg.err = errors.New("slow")
	if b.prefill(7) != nil {
		t.Fatal("failure must give the plain modal")
	}
	api.historyErr = errors.New("boom")
	if b.prefill(8) != nil {
		t.Fatal("history failure must give the plain modal")
	}
}

func TestCanPing(t *testing.T) {
	g := group.Group{Members: []snowflake.ID{1}}
	if !CanPing(g, 1, 0) || CanPing(g, 2, 0) || !CanPing(g, 2, discord.PermissionManageMessages) {
		t.Error("CanPing rules")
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
