package hook

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/disgoorg/snowflake/v2"
)

const (
	// BotWindow is how far back other bots' messages count as a conversation.
	BotWindow = 3 * time.Minute
	// BotMessages is the fewest messages from other bots within BotWindow.
	BotMessages = 2
	// BotCooldown is the least gap between two alarms for one channel: a
	// sample, so a long bot conversation costs at most one look an hour.
	BotCooldown = time.Hour
	// BotQuiet is how long after the bot's own post in a channel it stays quiet there.
	BotQuiet = 5 * time.Minute
)

// BotsAlarm is the alarm name of a BotConversation.
const BotsAlarm = "discord-bots"

// BotConversation says other bots are talking in a channel: ids and a count,
// never message text.
type BotConversation struct {
	Channel, LastMessage snowflake.ID
	Bots                 int // distinct bot authors in the window
}

func (BotConversation) Name() string { return BotsAlarm }

// Text renders the conversation as the alarm message: ids only.
func (c BotConversation) Text() string {
	return fmt.Sprintf("%s: channel=%s last_message=%s bots=%d; read the conversation only through the cleanroom",
		BotsAlarm, c.Channel, c.LastMessage, c.Bots)
}

type botMsg struct {
	author snowflake.ID
	at     time.Time
}

// BotWatch spots conversations among other bots. It keeps ids and times in
// memory only.
type BotWatch struct {
	mu     sync.Mutex
	msgs   map[snowflake.ID][]botMsg // other bots' recent messages per channel
	own    map[snowflake.ID]time.Time
	alarms map[snowflake.ID]time.Time
	path   string // where alarm times persist; empty keeps them in memory only
}

func NewBotWatch() *BotWatch {
	return &BotWatch{
		msgs:   map[snowflake.ID][]botMsg{},
		own:    map[snowflake.ID]time.Time{},
		alarms: map[snowflake.ID]time.Time{},
	}
}

// Keep persists the last alarm time per channel in path, so a restart does not
// alarm again within BotCooldown. A missing file starts empty; a broken one is
// an error.
func (w *BotWatch) Keep(path string, now time.Time) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.path = path
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var m map[string]int64
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("bot alarms %s: %w", path, err)
	}
	for k, sec := range m {
		id, err := strconv.ParseUint(k, 10, 64)
		if err != nil {
			continue
		}
		if t := time.Unix(sec, 0); now.Sub(t) < BotCooldown {
			w.alarms[snowflake.ID(id)] = t
		}
	}
	return nil
}

// save writes the alarm times; the caller holds mu.
func (w *BotWatch) save() {
	if w.path == "" {
		return
	}
	m := map[string]int64{}
	for c, t := range w.alarms {
		m[c.String()] = t.Unix()
	}
	raw, _ := json.Marshal(m)
	err := os.MkdirAll(filepath.Dir(w.path), 0o755)
	if err == nil {
		tmp := w.path + ".tmp"
		if err = os.WriteFile(tmp, raw, 0o600); err == nil {
			err = os.Rename(tmp, w.path)
		}
	}
	if err != nil {
		slog.Warn("hook: bot alarm times not saved", "err", err)
	}
}

// Own records that the bot itself posted in channel at now.
func (w *BotWatch) Own(channel snowflake.ID, now time.Time) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.own[channel] = now
}

// Bot records a message from another bot and returns the conversation when
// it is time to tell the manager: enough messages in the window, no alarm
// for the channel within BotCooldown and none of the bot's own posts within
// BotQuiet. The caller has checked that channel is a hook channel.
func (w *BotWatch) Bot(channel, message, author snowflake.ID, now time.Time) (BotConversation, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.forget(now)
	recent := append(w.msgs[channel], botMsg{author, now})
	w.msgs[channel] = recent
	if len(recent) < BotMessages {
		return BotConversation{}, false
	}
	if t, ok := w.alarms[channel]; ok && now.Sub(t) < BotCooldown {
		return BotConversation{}, false
	}
	if t, ok := w.own[channel]; ok && now.Sub(t) < BotQuiet {
		return BotConversation{}, false
	}
	authors := map[snowflake.ID]bool{}
	for _, m := range recent {
		authors[m.author] = true
	}
	w.alarms[channel] = now
	w.save()
	return BotConversation{Channel: channel, LastMessage: message, Bots: len(authors)}, true
}

// forget drops what is older than every window.
func (w *BotWatch) forget(now time.Time) {
	for c, ms := range w.msgs {
		keep := ms[:0]
		for _, m := range ms {
			if now.Sub(m.at) < BotWindow {
				keep = append(keep, m)
			}
		}
		if len(keep) == 0 {
			delete(w.msgs, c)
		} else {
			w.msgs[c] = keep
		}
	}
	for c, t := range w.own {
		if now.Sub(t) >= BotQuiet {
			delete(w.own, c)
		}
	}
	for c, t := range w.alarms {
		if now.Sub(t) >= BotCooldown {
			delete(w.alarms, c)
		}
	}
}
