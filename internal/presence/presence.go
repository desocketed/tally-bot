// Package presence picks the bot's custom status. The status says how busy
// someone is but never on what: an optional JSON file supplies the text, which
// is refused if it contains any denied substring, and otherwise a rotating
// whimsical line (or a sleeping one at night) is used.
package presence

import (
	"bufio"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// MaxLen is the longest custom status text Discord accepts.
const MaxLen = 128

// Every is how often the status is re-chosen.
const Every = 3 * time.Minute

// TypeCustom is the only status type supported.
const TypeCustom = "custom"

var (
	ErrType   = errors.New("presence type must be \"custom\"")
	ErrText   = errors.New("presence text is empty or too long")
	ErrDenied = errors.New("presence text contains a denied word")
	ErrUntil  = errors.New("presence until is not a unix time in the future")
)

var awake = []string{
	"Counting beads",
	"Sharpening the pencil",
	"Polishing the lantern",
	"Sorting the buttons",
	"Winding the clock",
	"Stacking the teacups",
}

const asleep = "Asleep on the abacus"

// Deny is a set of lowercase substrings no status may contain.
type Deny []string

// LoadDeny reads one substring per line; blank lines are skipped.
func LoadDeny(path string) (Deny, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var d Deny
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if w := strings.ToLower(strings.TrimSpace(sc.Text())); w != "" {
			d = append(d, w)
		}
	}
	return d, sc.Err()
}

func (d Deny) hits(text string) bool {
	low := strings.ToLower(text)
	for _, w := range d {
		if strings.Contains(low, w) {
			return true
		}
	}
	return false
}

// Parse validates the presence file's content. The returned text is safe to
// show: it is trimmed, within MaxLen and free of denied substrings. The
// returned time is the file's "until" (zero when absent); an until that is not
// an integer number of unix seconds after now refuses the file.
func Parse(data []byte, deny Deny, now time.Time) (string, time.Time, error) {
	var in struct {
		Text  string          `json:"text"`
		Type  string          `json:"type"`
		Until json.RawMessage `json:"until"`
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return "", time.Time{}, err
	}
	if in.Type != "" && in.Type != TypeCustom {
		return "", time.Time{}, ErrType
	}
	var until time.Time
	if len(in.Until) > 0 {
		secs, err := strconv.ParseInt(string(in.Until), 10, 64)
		if err != nil || secs <= now.Unix() {
			return "", time.Time{}, ErrUntil
		}
		until = time.Unix(secs, 0)
	}
	text := strings.TrimSpace(in.Text)
	if text == "" || utf8.RuneCountInString(text) > MaxLen {
		return "", time.Time{}, ErrText
	}
	if deny.hits(text) {
		return "", time.Time{}, ErrDenied
	}
	return text, until, nil
}

// Default is the built-in line for now: a sleeping one from 23:00 to 08:00 in
// loc, otherwise one that rotates every Every.
func Default(now time.Time, loc *time.Location) string {
	local := now.In(loc)
	if h := local.Hour(); h >= 23 || h < 8 {
		return asleep
	}
	slot := int(now.Unix() / int64(Every/time.Second))
	return awake[slot%len(awake)]
}

// Source says where a chosen text came from.
type Source string

const (
	FromFile     Source = "file"
	FromRotation Source = "rotation"
)

// Choice is the status to show. Until is when a file's text stops applying
// (zero for rotation or a file without "until").
type Choice struct {
	Text   string
	Source Source
	Until  time.Time
}

// Choose returns the status: the file's when it is present, valid and not
// expired, otherwise Default. A missing file is normal; a refused one is
// reported in the second result so the caller can log it (never the text).
func Choose(path string, deny Deny, now time.Time, loc *time.Location) (Choice, error) {
	def := Choice{Text: Default(now, loc), Source: FromRotation}
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return def, nil
		}
		return def, err
	}
	text, until, err := Parse(b, deny, now)
	if err != nil {
		return def, err
	}
	return Choice{Text: text, Source: FromFile, Until: until}, nil
}

// Tracker logs presence events: a refused file, a file that has expired, and
// each time a status is applied.
type Tracker struct {
	Log   *slog.Logger
	until time.Time // expiry of the file last chosen, zero if none
}

// Observe records the outcome of Choose at now. A file that was in force and
// has now run out is logged as expired (INFO) rather than refused (WARN).
func (t *Tracker) Observe(c Choice, err error, now time.Time) {
	expired := errors.Is(err, ErrUntil) && !t.until.IsZero() && !now.Before(t.until)
	switch {
	case expired:
		t.Log.Info("presence file expired")
	case err != nil:
		t.Log.Warn("presence: text file refused", "err", err)
	}
	t.until = c.Until
}

// Applied logs that c was set as the bot's status.
func (t *Tracker) Applied(c Choice) {
	t.Log.Info("presence set", "source", string(c.Source), "text", c.Text)
}
