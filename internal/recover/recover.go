// Package recover restores state at startup: it deletes orphaned roles,
// ends groups whose expiry was missed and rearms the timers of the rest.
package recover

import (
	"log/slog"
	"time"

	"github.com/disgoorg/disgo/rest"
	"github.com/disgoorg/snowflake/v2"

	"ping-groups/internal/group"
	"ping-groups/internal/logging"
	"ping-groups/internal/store"
)

// Roles is the REST surface the sweep needs.
type Roles interface {
	DeleteRole(guild, role snowflake.ID, opts ...rest.RequestOpt) error
}

// Run sweeps stored roles without a group, then calls expire for every group
// already past its end and arm for every other one.
func Run(st *store.Store, roles Roles, now time.Time, expire, arm func(group.Group)) {
	for role, r := range st.Roles() {
		if _, ok := st.Group(role); ok {
			continue
		}
		err := roles.DeleteRole(r.Guild, role)
		if err != nil && !rest.IsJSONErrorCode(err, rest.JSONErrorCodeUnknownRole) {
			slog.Warn("orphan role not deleted", logging.KeyRole, role, logging.KeyErr, err)
			continue
		}
		if err := st.Forget(role); err != nil {
			slog.Error("forget orphan role", logging.KeyRole, role, logging.KeyErr, err)
		}
		slog.Info("orphan role deleted", logging.KeyRole, role)
	}
	for _, g := range st.Groups() {
		if !g.EndsAt.After(now) {
			expire(g)
		} else {
			arm(g)
		}
	}
}
