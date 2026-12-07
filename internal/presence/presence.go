// Package presence picks the bot's custom status. The status says how busy
// someone is but never on what: an optional JSON file supplies the text, which
// is refused if it contains any denied substring, and otherwise a rotating
// whimsical line (or a sleeping one at night) is used.
package presence

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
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
// show: it is trimmed, within MaxLen and free of denied substrings.
func Parse(data []byte, deny Deny) (string, error) {
	var in struct {
		Text string `json:"text"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return "", err
	}
	if in.Type != "" && in.Type != TypeCustom {
		return "", ErrType
	}
	text := strings.TrimSpace(in.Text)
	if text == "" || utf8.RuneCountInString(text) > MaxLen {
		return "", ErrText
	}
	if deny.hits(text) {
		return "", ErrDenied
	}
	return text, nil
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

// Choose returns the status text: the file's when it is present and valid,
// otherwise Default. A missing file is normal; a refused one is reported in
// the second result so the caller can log it (never the text).
func Choose(path string, deny Deny, now time.Time, loc *time.Location) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Default(now, loc), nil
		}
		return Default(now, loc), err
	}
	text, err := Parse(b, deny)
	if err != nil {
		return Default(now, loc), err
	}
	return text, nil
}
