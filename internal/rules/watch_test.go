package rules

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatch(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.toml")
	write := func(s string) {
		tmp := path + ".new"
		if err := os.WriteFile(tmp, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(tmp, path); err != nil { // as an editor does
			t.Fatal(err)
		}
	}
	write("[server.1]\nping-groups = \"on\"\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got, bad := make(chan *Rules, 4), make(chan error, 4)
	go Watch(ctx, path, 5*time.Millisecond, func(r *Rules) { got <- r }, func(e error) { bad <- e })

	place := Place{Guild: 1, Channel: 10}
	write("[server.1]\nping-groups = \"off\"\n")
	select {
	case r := <-got:
		if m := r.Mode(PingGroups, place); m != Off {
			t.Fatalf("new mode %v, want off", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("valid change not applied")
	}

	write("this is [not toml")
	select {
	case <-bad:
	case <-got:
		t.Fatal("invalid file applied")
	case <-time.After(2 * time.Second):
		t.Fatal("invalid change not reported")
	}

	write("[server.1]\nping-groups = \"on\"\n")
	select {
	case r := <-got:
		if m := r.Mode(PingGroups, place); m != Stable {
			t.Fatalf("mode after fix %v, want stable", m)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("fixed file not applied")
	}
}
