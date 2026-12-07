package recover

import (
	"path/filepath"
	"testing"
	"time"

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
