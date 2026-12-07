// Package group holds the ping group domain: validation, durations and membership.
package group

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // "tonight" must not depend on the host's zoneinfo

	"github.com/disgoorg/snowflake/v2"
)

const (
	NameMin, NameMax = 2, 32
	DescriptionMax   = 1000
	MessageMax       = 1500
	CustomMin        = 15 * time.Minute
	CustomMax        = 72 * time.Hour
)

var (
	ErrName     = fmt.Errorf("name must be %d-%d characters, without @ # : ` or a reserved word", NameMin, NameMax)
	ErrDuration = fmt.Errorf("duration must be between %s and %s, like 90m or 2h30m", CustomMin, CustomMax)
	ErrFull     = errors.New("the group is full")
	ErrMember   = errors.New("already in the group")
	ErrNotIn    = errors.New("not in the group")
)

var reserved = []string{"everyone", "here", "admin", "mod", "moderator"}

// tonight is the zone and hour "tonight" ends at.
var tonight = mustZone("America/New_York")

const tonightHour = 2

func mustZone(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return loc
}

// Reminder asks for a DM Lead before the group ends.
type Reminder struct {
	User snowflake.ID  `json:"user"`
	Lead time.Duration `json:"lead"`
}

// Group is one active ping group. Its role ID is its identity.
type Group struct {
	Role        snowflake.ID   `json:"role"`
	Guild       snowflake.ID   `json:"guild"`
	Channel     snowflake.ID   `json:"channel"`
	Message     snowflake.ID   `json:"message"`
	Creator     snowflake.ID   `json:"creator"`
	Name        string         `json:"name"`
	Description string         `json:"description"`
	EndsAt      time.Time      `json:"ends_at"`
	Slots       int            `json:"slots"` // 0: unlimited
	Members     []snowflake.ID `json:"members"`
	Reminders   []Reminder     `json:"reminders"`
}

// RolePrefix marks every role the bot creates, so its roles stay recognisable
// even if the state file is lost. People never type role names here: the bot
// pings for them, so the mark costs nothing.
const RolePrefix = "⏳ "

// RoleName is the Discord role name for a group called name.
func RoleName(name string) string { return RolePrefix + name }

// ValidName trims name and checks it.
func ValidName(name string) (string, error) {
	name = strings.TrimSpace(name)
	n := len([]rune(name))
	if n < NameMin || n > NameMax || strings.ContainsAny(name, "@#:`") {
		return "", ErrName
	}
	if slices.Contains(reserved, strings.ToLower(name)) {
		return "", ErrName
	}
	return name, nil
}

// EndsAt turns a duration choice ("1h", "3h", "tonight", "24h" or "custom")
// into an end time after now. custom is only read for "custom".
func EndsAt(choice, custom string, now time.Time) (time.Time, error) {
	switch choice {
	case "1h", "3h", "24h":
		d, _ := time.ParseDuration(choice)
		return now.Add(d), nil
	case "tonight":
		return Tonight(now), nil
	case "custom":
		d, err := time.ParseDuration(strings.TrimSpace(custom))
		if err != nil || d < CustomMin || d > CustomMax {
			return time.Time{}, ErrDuration
		}
		return now.Add(d), nil
	}
	return time.Time{}, ErrDuration
}

// Tonight is the next 02:00 America/New_York strictly after now. On the
// spring-forward night 02:00 does not exist and it ends at the jump (03:00 EDT).
func Tonight(now time.Time) time.Time {
	local := now.In(tonight)
	y, m, d := local.Date()
	end := at(y, m, d)
	if !end.After(now) {
		end = at(y, m, d+1)
	}
	return end
}

// at is tonightHour on that day; Go may normalise a skipped hour backwards.
func at(y int, m time.Month, d int) time.Time {
	t := time.Date(y, m, d, tonightHour, 0, 0, 0, tonight)
	if t.Hour() < tonightHour {
		t = t.Add(time.Hour)
	}
	return t
}

// Join adds user, honouring the slot count.
func (g *Group) Join(user snowflake.ID) error {
	if slices.Contains(g.Members, user) {
		return ErrMember
	}
	if g.Slots > 0 && len(g.Members) >= g.Slots {
		return ErrFull
	}
	g.Members = append(g.Members, user)
	return nil
}

// Free is how many more people fit; -1 for a group without a limit.
func (g Group) Free() int {
	if g.Slots == 0 {
		return -1
	}
	return max(g.Slots-len(g.Members), 0)
}

// CanAdd is the creator, a current member, or a moderator.
func (g Group) CanAdd(user snowflake.ID, mod bool) bool {
	return mod || user == g.Creator || slices.Contains(g.Members, user)
}

// Leave removes user.
func (g *Group) Leave(user snowflake.ID) error {
	i := slices.Index(g.Members, user)
	if i < 0 {
		return ErrNotIn
	}
	g.Members = slices.Delete(g.Members, i, i+1)
	return nil
}

// Remind sets or, with lead 0, clears the user's reminder.
func (g *Group) Remind(user snowflake.ID, lead time.Duration) {
	g.Reminders = slices.DeleteFunc(g.Reminders, func(r Reminder) bool { return r.User == user })
	if lead > 0 {
		g.Reminders = append(g.Reminders, Reminder{User: user, Lead: lead})
	}
}
