package recover

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/group"
	"ping-groups/internal/store"
)

type roles struct{ deleted []snowflake.ID }

func (r *roles) DeleteRole(_, role snowflake.ID, _ ...rest.RequestOpt) error {
	r.deleted = append(r.deleted, role)
	return nil
}

type guild struct {
	roles
	list     []discord.Role
	audit    []discord.AuditLogEntry
	auditErr error
	reads    int
}

func (g *guild) GetRoles(snowflake.ID, ...rest.RequestOpt) ([]discord.Role, error) {
	return g.list, nil
}

func (g *guild) GetAuditLog(_, _ snowflake.ID, _ discord.AuditLogEvent, _, _ snowflake.ID, _ int, _ ...rest.RequestOpt) (*discord.AuditLog, error) {
	g.reads++
	return &discord.AuditLog{AuditLogEntries: g.audit}, g.auditErr
}

func created(user, role snowflake.ID) discord.AuditLogEntry {
	return discord.AuditLogEntry{UserID: user, TargetID: &role, ActionType: discord.AuditLogEventRoleCreate}
}

func TestStrays(t *testing.T) {
	const self, other, gid = 100, 200, 9
	st, _ := store.Open(filepath.Join(t.TempDir(), "s.json"))
	_ = st.AddRole(gid, 1, time.Unix(0, 0))
	icon := "x"
	g := &guild{
		list: []discord.Role{
			{ID: gid, Name: "@everyone"},       // never
			{ID: 1, Name: "⏳ live group"},      // stored
			{ID: 2, Name: "⏳ lost group"},      // marker
			{ID: 3, Name: "Let's play Meccha"}, // audit log, self
			{ID: 4, Name: "Raiders"},           // audit log, someone else
			{ID: 5, Name: "Friends"},           // no proof
			{ID: 6, Name: "⏳ admins", Permissions: discord.PermissionAdministrator},
			{ID: 7, Name: "⏳ shiny", Color: 0xff0000},
			{ID: 8, Name: "⏳ bot", Managed: true},
			{ID: 10, Name: "⏳ pinned", Mentionable: true},
			{ID: 11, Name: "⏳ icon", Icon: &icon},
			{ID: 12, Name: "⏳ this name is far too long for a group to have"},
			{ID: 13, Name: "Hoisted", Hoist: true},
		},
		audit: []discord.AuditLogEntry{created(self, 3), created(other, 4), created(self, 13)},
	}
	Strays(st, g, self, gid)
	if want := []snowflake.ID{2, 3}; !slices.Equal(g.deleted, want) {
		t.Errorf("deleted = %v, want %v", g.deleted, want)
	}
	if g.reads != 1 {
		t.Errorf("audit log read %d times", g.reads)
	}
}

func TestStraysWithoutAudit(t *testing.T) {
	st, _ := store.Open(filepath.Join(t.TempDir(), "s.json"))
	g := &guild{
		list:     []discord.Role{{ID: 2, Name: "⏳ lost"}, {ID: 3, Name: "Meccha"}},
		audit:    []discord.AuditLogEntry{created(100, 3)},
		auditErr: errors.New("missing access"),
	}
	Strays(st, g, 100, 9)
	if want := []snowflake.ID{2}; !slices.Equal(g.deleted, want) {
		t.Errorf("deleted = %v, want %v", g.deleted, want)
	}
	g.deleted, g.auditErr = nil, nil
	Strays(st, g, 0, 9) // self unknown: marker only
	if want := []snowflake.ID{2}; !slices.Equal(g.deleted, want) {
		t.Errorf("deleted = %v, want %v", g.deleted, want)
	}
}

func TestRun(t *testing.T) {
	st, _ := store.Open(filepath.Join(t.TempDir(), "s.json"))
	now := time.Unix(10000, 0)
	for _, r := range []snowflake.ID{1, 2, 3} {
		_ = st.AddRole(9, r, now)
	}
	_ = st.PutGroup(group.Group{Role: 1, Guild: 9, EndsAt: now.Add(-time.Minute)})
	_ = st.PutGroup(group.Group{Role: 2, Guild: 9, EndsAt: now.Add(time.Minute)})

	rs := &roles{}
	var expired, armed []snowflake.ID
	Run(st, rs, now,
		func(g group.Group) { expired = append(expired, g.Role) },
		func(g group.Group) { armed = append(armed, g.Role) })

	if len(rs.deleted) != 1 || rs.deleted[0] != 3 {
		t.Errorf("deleted = %v", rs.deleted)
	}
	if _, ok := st.Roles()[3]; ok {
		t.Error("orphan still stored")
	}
	if len(expired) != 1 || expired[0] != 1 || len(armed) != 1 || armed[0] != 2 {
		t.Errorf("expired=%v armed=%v", expired, armed)
	}
}
