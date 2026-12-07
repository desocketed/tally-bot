package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"ping-groups/internal/group"
)

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	end := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	if err := st.AddRole(7, 1, end); err != nil {
		t.Fatal(err)
	}
	if err := st.AddRole(7, 2, end); err != nil {
		t.Fatal(err)
	}
	if err := st.PutGroup(group.Group{Role: 1, Guild: 7, Name: "a", EndsAt: end}); err != nil {
		t.Fatal(err)
	}

	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if g, ok := st.Group(1); !ok || g.Name != "a" || !g.EndsAt.Equal(end) {
		t.Errorf("group = %+v, %v", g, ok)
	}
	if r := st.Roles(); len(r) != 2 || r[2] != (Role{Guild: 7, Expires: end}) {
		t.Errorf("roles = %v", r)
	}

	if err := st.DropGroup(1); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Group(1); ok || len(st.Roles()) != 2 {
		t.Error("DropGroup must keep the role")
	}
	if err := st.Forget(1); err != nil {
		t.Fatal(err)
	}
	if len(st.Roles()) != 1 {
		t.Error("Forget must drop the role")
	}
}

func TestLegacyRoles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(path, []byte(`{"groups":{},"roles":{"5":"7"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if r := st.Roles(); r[5] != (Role{Guild: 7}) {
		t.Errorf("roles = %v", r)
	}
}

func TestGroupsSorted(t *testing.T) {
	st, _ := Open(filepath.Join(t.TempDir(), "s.json"))
	now := time.Now()
	_ = st.PutGroup(group.Group{Role: 1, EndsAt: now.Add(time.Hour)})
	_ = st.PutGroup(group.Group{Role: 2, EndsAt: now})
	if gs := st.Groups(); gs[0].Role != 2 || gs[1].Role != 1 {
		t.Errorf("order = %v, %v", gs[0].Role, gs[1].Role)
	}
}
