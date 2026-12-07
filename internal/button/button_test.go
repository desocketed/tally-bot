package button

import "testing"

func TestIDRoundTrip(t *testing.T) {
	for _, a := range []Action{Join, Leave, Ping, End, Remind, PingSubmit, Add, AddPick} {
		got, role, err := Parse(ID(a, 42))
		if err != nil || got != a || role != 42 {
			t.Errorf("%s: %s %d %v", a, got, role, err)
		}
	}
	for _, bad := range []string{"", "join", "join:x", "nope:1", "create"} {
		if _, _, err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) accepted", bad)
		}
	}
}

func TestLead(t *testing.T) {
	for _, l := range Leads {
		if got, err := Lead(l.Lead.String()); err != nil || got != l.Lead {
			t.Errorf("Lead(%s) = %v, %v", l.Lead, got, err)
		}
	}
	if _, err := Lead("-1h"); err == nil {
		t.Error("negative lead accepted")
	}
}
