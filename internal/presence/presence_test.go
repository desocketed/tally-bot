package presence

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

var ny = time.FixedZone("EST", -5*3600)

func at(h int) time.Time { return time.Date(2026, 12, 7, h, 0, 0, 0, ny) }

func TestParse(t *testing.T) {
	deny := Deny{"secret"}
	cases := []struct {
		in   string
		want string
		err  error
	}{
		{`{"text":" Busy bees ","type":"custom"}`, "Busy bees", nil},
		{`{"text":"Busy"}`, "Busy", nil},
		{`{"text":"Busy","type":"playing"}`, "", ErrType},
		{`{"text":""}`, "", ErrText},
		{`{"text":"` + strings.Repeat("x", MaxLen+1) + `"}`, "", ErrText},
		{`{"text":"Top SeCrEt"}`, "", ErrDenied},
	}
	for _, c := range cases {
		got, err := Parse([]byte(c.in), deny)
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: got %q %v", c.in, got, err)
		}
	}
	if _, err := Parse([]byte(`nope`), deny); err == nil {
		t.Error("bad json accepted")
	}
}

func TestDefaultNightAndRotation(t *testing.T) {
	for _, h := range []int{23, 0, 7} {
		if got := Default(at(h), ny); got != asleep {
			t.Errorf("hour %d: %q", h, got)
		}
	}
	seen := map[string]bool{}
	for m := 0; m < 60*len(awake); m += 3 {
		l := Default(at(12).Add(time.Duration(m)*time.Minute), ny)
		if !slices.Contains(awake, l) {
			t.Fatalf("not an awake line: %q", l)
		}
		seen[l] = true
	}
	if len(seen) != len(awake) {
		t.Errorf("rotation shows %d of %d lines", len(seen), len(awake))
	}
}

func TestChoose(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "presence.json")
	now := at(12)

	got, err := Choose(p, nil, now, ny)
	if err != nil || got != Default(now, ny) {
		t.Fatalf("missing file: %q %v", got, err)
	}
	if err := os.WriteFile(p, []byte(`{"text":"Busy bees"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Choose(p, nil, now, ny); err != nil || got != "Busy bees" {
		t.Fatalf("valid file: %q %v", got, err)
	}
	got, err = Choose(p, Deny{"bees"}, now, ny)
	if !errors.Is(err, ErrDenied) || got != Default(now, ny) {
		t.Fatalf("denied file: %q %v", got, err)
	}
}

func TestLoadDeny(t *testing.T) {
	p := filepath.Join(t.TempDir(), "deny.txt")
	if err := os.WriteFile(p, []byte("Foo\n\n  bar  \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, err := LoadDeny(p)
	if err != nil || !slices.Equal(d, Deny{"foo", "bar"}) {
		t.Fatalf("%v %v", d, err)
	}
}
