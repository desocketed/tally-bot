package presence

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
		{`{"text":"Busy","until":"soon"}`, "", ErrUntil},
		{`{"text":"Busy","until":1.5}`, "", ErrUntil},
		{`{"text":"Busy","until":1}`, "", ErrUntil},
		{`{"text":"Busy","until":4102444800}`, "Busy", nil},
	}
	for _, c := range cases {
		got, _, err := Parse([]byte(c.in), deny, at(12))
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("%s: got %q %v", c.in, got, err)
		}
	}
	if _, _, err := Parse([]byte(`nope`), deny, at(12)); err == nil {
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
	if err != nil || got.Text != Default(now, ny) || got.Source != FromRotation {
		t.Fatalf("missing file: %+v %v", got, err)
	}
	if err := os.WriteFile(p, []byte(`{"text":"Busy bees"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := Choose(p, nil, now, ny); err != nil || got.Text != "Busy bees" || got.Source != FromFile {
		t.Fatalf("valid file: %+v %v", got, err)
	}
	got, err = Choose(p, Deny{"bees"}, now, ny)
	if !errors.Is(err, ErrDenied) || got.Text != Default(now, ny) {
		t.Fatalf("denied file: %+v %v", got, err)
	}
}

func TestChooseUntil(t *testing.T) {
	p := filepath.Join(t.TempDir(), "presence.json")
	now := at(12)
	until := now.Add(10 * time.Minute)
	body := `{"text":"Busy bees","until":` + strconv.FormatInt(until.Unix(), 10) + `}`
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := Choose(p, nil, now, ny)
	if err != nil || got.Text != "Busy bees" || !got.Until.Equal(until) {
		t.Fatalf("before expiry: %+v %v", got, err)
	}
	got, err = Choose(p, nil, until, ny)
	if !errors.Is(err, ErrUntil) || got.Source != FromRotation || got.Text != Default(until, ny) {
		t.Fatalf("at expiry: %+v %v", got, err)
	}
}

func TestTrackerLogs(t *testing.T) {
	var buf strings.Builder
	tr := &Tracker{Log: slog.New(slog.NewTextHandler(&buf, nil))}
	now := at(12)
	until := now.Add(time.Minute)

	tr.Observe(Choice{Text: "Busy", Source: FromFile, Until: until}, nil, now)
	tr.Applied(Choice{Text: "Busy", Source: FromFile})
	if out := buf.String(); !strings.Contains(out, "presence set") || !strings.Contains(out, "source=file") || strings.Contains(out, "WARN") {
		t.Fatalf("set: %q", out)
	}

	buf.Reset()
	tr.Observe(Choice{Source: FromRotation}, ErrUntil, until)
	if out := buf.String(); !strings.Contains(out, "level=INFO") || !strings.Contains(out, "expired") {
		t.Fatalf("expiry: %q", out)
	}

	buf.Reset()
	tr.Observe(Choice{Source: FromRotation}, ErrUntil, until.Add(time.Minute))
	if out := buf.String(); !strings.Contains(out, "level=WARN") || strings.Contains(out, "expired") {
		t.Fatalf("invalid until: %q", out)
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
