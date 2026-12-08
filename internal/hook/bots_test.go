package hook

import (
	"testing"
	"time"
)

// The watch takes its time as an argument, so t0 plus an offset is the fake clock.
var t0 = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)

func TestBotWatchThreshold(t *testing.T) {
	w := NewBotWatch()
	if _, ok := w.Bot(1, 10, 7, t0); ok {
		t.Fatal("one message is no conversation")
	}
	c, ok := w.Bot(1, 11, 8, t0.Add(time.Minute))
	if !ok || c.Bots != 2 || c.LastMessage != 11 || c.Channel != 1 {
		t.Fatalf("two messages: %+v, %v", c, ok)
	}
	want := "discord-bots: channel=1 last_message=11 bots=2; read the conversation only through the cleanroom"
	if c.Text() != want || c.Name() != "discord-bots" {
		t.Errorf("text %q", c.Text())
	}
}

func TestBotWatchWindow(t *testing.T) {
	w := NewBotWatch()
	w.Bot(1, 10, 7, t0)
	if _, ok := w.Bot(1, 11, 7, t0.Add(BotWindow)); ok {
		t.Error("first message left the window")
	}
	if c, ok := w.Bot(1, 12, 7, t0.Add(BotWindow+time.Second)); !ok || c.Bots != 1 {
		t.Errorf("one bot, two messages: %+v, %v", c, ok)
	}
}

func TestBotWatchCooldownPerChannel(t *testing.T) {
	w := NewBotWatch()
	w.Bot(1, 10, 7, t0)
	if _, ok := w.Bot(1, 11, 7, t0); !ok {
		t.Fatal("first alarm")
	}
	at := t0.Add(BotCooldown - time.Minute)
	w.Bot(1, 12, 7, at)
	if _, ok := w.Bot(1, 13, 7, at); ok {
		t.Error("inside the cooldown")
	}
	w.Bot(2, 20, 7, at)
	if _, ok := w.Bot(2, 21, 7, at); !ok {
		t.Error("other channel has its own cooldown")
	}
	at = t0.Add(BotCooldown + BotWindow)
	w.Bot(1, 14, 7, at)
	if _, ok := w.Bot(1, 15, 7, at); !ok {
		t.Error("after the cooldown")
	}
}

func TestBotWatchQuietAfterOwnPost(t *testing.T) {
	w := NewBotWatch()
	w.Own(1, t0)
	at := t0.Add(BotQuiet - time.Second)
	w.Bot(1, 10, 7, at)
	if _, ok := w.Bot(1, 11, 7, at); ok {
		t.Error("we just posted")
	}
	at = t0.Add(BotQuiet + BotWindow)
	w.Bot(1, 12, 7, at)
	if _, ok := w.Bot(1, 13, 7, at); !ok {
		t.Error("quiet time over")
	}
	w.Own(2, at)
	w.Bot(3, 30, 7, at)
	if _, ok := w.Bot(3, 31, 7, at); !ok {
		t.Error("own post elsewhere does not matter")
	}
}
