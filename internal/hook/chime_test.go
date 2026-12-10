package hook

import (
	"strings"
	"testing"
	"time"
)

func TestNames(t *testing.T) {
	for text, want := range map[string]bool{
		"tally":                 true,
		"hey Tally, thoughts?":  true,
		"what does TALLY think": true,
		"Tally's take":          true,
		"(tally)":               true,
		"tallying the votes":    false,
		"mentally":              false,
		"tally_bot":             false,
		"tallyé":                false,
		"keep a tally. ok":      true,
		"":                      false,
		"mentally tally":        true,
	} {
		if got := Names(text, "tally"); got != want {
			t.Errorf("Names(%q) = %v, want %v", text, got, want)
		}
	}
}

func TestChimeWatch(t *testing.T) {
	const ch, other = 10, 11
	t0 := time.Unix(1000, 0)
	w := NewChimeWatch()
	at := func(d time.Duration) time.Time { return t0.Add(d) }

	if _, ok := w.Human(ch, 1, 5, false, at(0)); ok {
		t.Fatal("first sight of a channel must not sample")
	}
	c, ok := w.Human(ch, 2, 5, true, at(time.Minute))
	if !ok || c.Reason != ByName || c.Message != 2 || c.Channel != ch || c.Author != 5 {
		t.Fatalf("name: %+v %v", c, ok)
	}
	if _, ok := w.Human(ch, 3, 6, true, at(5*time.Minute)); ok {
		t.Error("second name within the cooldown")
	}
	if c, ok := w.Human(ch, 4, 6, true, at(11*time.Minute)); !ok || c.Reason != ByName {
		t.Errorf("name after the cooldown: %+v %v", c, ok)
	}
	if _, ok := w.Human(ch, 5, 6, false, at(time.Hour)); ok {
		t.Error("sample within an hour of the last alarm")
	}
	if c, ok := w.Human(ch, 6, 6, false, at(72*time.Minute)); !ok || c.Reason != Sample {
		t.Errorf("sample after an hour: %+v %v", c, ok)
	}
	if _, ok := w.Human(ch, 7, 6, false, at(80*time.Minute)); ok {
		t.Error("second sample within the hour")
	}
	if c, ok := w.Human(other, 8, 6, true, at(80*time.Minute)); !ok || c.Reason != ByName {
		t.Errorf("channels are separate: %+v %v", c, ok)
	}
}

func TestChimeText(t *testing.T) {
	got := Chime{Reason: ByName, Channel: 1, Message: 2, Author: 3}.Text()
	if !strings.HasPrefix(got, "discord-chime: reason=name channel=1 message=2 author=3;") {
		t.Error(got)
	}
}
