package rules

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWithDoesNotChangeOriginal(t *testing.T) {
	r, _ := Parse([]byte("[server.1]\nmusic = \"stable\"\n"))
	n := r.With(Channel, 5, Music, Beta, true)
	if _, ok := r.Own(Channel, 5, Music); ok {
		t.Fatal("original changed")
	}
	if m, ok := n.Own(Channel, 5, Music); !ok || m != Beta {
		t.Fatalf("own = %v %v", m, ok)
	}
	if m, _ := n.Own(Server, 1, Music); m != Stable {
		t.Fatal("copy lost the server rule")
	}
	back := n.With(Channel, 5, Music, Off, false)
	if _, ok := back.Own(Channel, 5, Music); ok {
		t.Fatal("rule not removed")
	}
	if strings.Contains(string(back.Marshal()), "channel") {
		t.Fatalf("empty scope kept:\n%s", back.Marshal())
	}
}

func TestMarshalIsStableAndRoundTrips(t *testing.T) {
	var r *Rules
	r = r.With(Channel, 20, Hook, Stable, true)
	r = r.With(Server, 9, Music, Beta, true)
	r = r.With(Channel, 3, Music, Stable, true)
	r = r.With(Channel, 3, PingGroups, Off, true)
	r = r.With(Server, 9, PingGroups, Stable, true)
	want := "[server.9]\nping-groups = \"on\"\nmusic = \"beta\"\n\n" +
		"[channel.3]\nping-groups = \"off\"\nmusic = \"stable\"\n\n" +
		"[channel.20]\nhook = \"on\"\n"
	if got := string(r.Marshal()); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	back, err := Parse(r.Marshal())
	if err != nil {
		t.Fatal(err)
	}
	if string(back.Marshal()) != want {
		t.Fatal("round trip changed the file")
	}
}

func TestSaveReplacesAtomically(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.toml")
	if err := os.WriteFile(path, []byte("[server.1]\nmusic = \"stable\"\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	r := (*Rules)(nil).With(Server, 2, Hook, Stable, true)
	if err := r.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if m, ok := got.Own(Server, 2, Hook); !ok || m != Stable {
		t.Fatal("saved rule missing")
	}
	if _, ok := got.Own(Server, 1, Music); ok {
		t.Fatal("old content survived")
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 {
		t.Fatalf("temp file left behind: %v", ents)
	}
}

func TestSaveFailureLeavesFileAlone(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory modes")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "rules.toml")
	if err := os.WriteFile(path, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if err := (*Rules)(nil).Save(path); err == nil {
		t.Fatal("expected an error")
	}
	if b, _ := os.ReadFile(path); string(b) != "keep" {
		t.Fatalf("file changed: %q", b)
	}
}
