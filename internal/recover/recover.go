// Package recover restores state at startup and sweeps the bot's roles: it
// deletes orphaned and stray roles, ends groups whose expiry was missed and
// rearms the timers of the rest.
package recover

import (
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/disgoorg/disgo/discord"
	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/group"
	"ping-groups/internal/logging"
	"ping-groups/internal/store"
)

// Roles is the REST surface the orphan sweep needs.
type Roles interface {
	DeleteRole(guild, role snowflake.ID, opts ...rest.RequestOpt) error
}

// Guild is the REST surface the stray sweep needs.
type Guild interface {
	Roles
	GetRoles(guild snowflake.ID, opts ...rest.RequestOpt) ([]discord.Role, error)
	GetAuditLog(guild, user snowflake.ID, action discord.AuditLogEvent, before, after snowflake.ID, limit int, opts ...rest.RequestOpt) (*discord.AuditLog, error)
}

// Run sweeps stored roles without a group, then calls expire for every group
// already past its end and arm for every other one.
func Run(st *store.Store, roles Roles, now time.Time, expire, arm func(group.Group)) {
	Orphans(st, roles)
	for _, g := range st.Groups() {
		if !g.EndsAt.After(now) {
			expire(g)
		} else {
			arm(g)
		}
	}
}

// Orphans deletes every stored role that has no group left.
func Orphans(st *store.Store, roles Roles) {
	for role, r := range st.Roles() {
		if _, ok := st.Group(role); ok {
			continue
		}
		err := roles.DeleteRole(r.Guild, role)
		if err != nil && !rest.IsJSONErrorCode(err, rest.JSONErrorCodeUnknownRole) {
			slog.Warn("orphan role not deleted", logging.KeyGuild, r.Guild, logging.KeyRole, role, logging.KeyErr, err)
			continue
		}
		if err := st.Forget(role); err != nil {
			slog.Error("forget orphan role", logging.KeyRole, role, logging.KeyErr, err)
		}
		slog.Info("orphan role deleted", logging.KeyGuild, r.Guild, logging.KeyRole, role)
	}
}

// Strays deletes roles in guild that are not stored but that the bot made:
// shaped like its roles (see Shaped) and either named with group.RolePrefix
// or created by self according to the audit log. Every other role is left
// alone. self 0 skips the audit log.
func Strays(st *store.Store, api Guild, self, guild snowflake.ID) {
	roles, err := api.GetRoles(guild)
	if err != nil {
		slog.Warn("list roles for the sweep", logging.KeyGuild, guild, logging.KeyErr, err)
		return
	}
	stored := st.Roles()
	var made map[snowflake.ID]bool // from the audit log, read once if needed
	for _, r := range roles {
		if _, ok := stored[r.ID]; ok || r.ID == guild || !Shaped(r) { // guild: @everyone
			continue
		}
		proof := "marker"
		if !strings.HasPrefix(r.Name, group.RolePrefix) {
			if made == nil {
				made = createdBy(api, guild, self)
			}
			if !made[r.ID] {
				continue
			}
			proof = "audit log"
		}
		err := api.DeleteRole(guild, r.ID)
		if err != nil && !rest.IsJSONErrorCode(err, rest.JSONErrorCodeUnknownRole) {
			slog.Warn("stray role not deleted", logging.KeyGuild, guild, logging.KeyRole, r.ID, logging.KeyErr, err)
			continue
		}
		slog.Info("stray role deleted", logging.KeyGuild, guild, logging.KeyRole, r.ID, "name", r.Name, "proof", proof)
	}
}

// Shaped reports whether r looks exactly like a role the bot creates: no
// permissions, colour, icon, hoist or mention, not managed, and a name a
// group could have, with or without the marker.
func Shaped(r discord.Role) bool {
	if r.Permissions != 0 || r.Managed || r.Hoist || r.Mentionable || r.Color != 0 ||
		r.RoleColors.PrimaryColor != 0 || r.RoleColors.SecondaryColor != nil || r.Icon != nil || r.Emoji != nil || r.Tags != nil {
		return false
	}
	n := utf8.RuneCountInString(strings.TrimPrefix(r.Name, group.RolePrefix))
	return n >= group.NameMin && n <= group.NameMax
}

// createdBy is the set of roles self created, from the audit log's latest
// role creations; empty when it cannot be read.
func createdBy(api Guild, guild, self snowflake.ID) map[snowflake.ID]bool {
	made := map[snowflake.ID]bool{}
	if self == 0 {
		return made
	}
	log, err := api.GetAuditLog(guild, self, discord.AuditLogEventRoleCreate, 0, 0, 100)
	if err != nil {
		slog.Warn("read audit log for the sweep", logging.KeyGuild, guild, logging.KeyErr, err)
		return made
	}
	for _, e := range log.AuditLogEntries {
		if e.UserID == self && e.ActionType == discord.AuditLogEventRoleCreate && e.TargetID != nil {
			made[*e.TargetID] = true
		}
	}
	return made
}
