package provision

import (
	"context"
	"database/sql"
	"errors"

	"github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/hostpg"
	"github.com/nakroteck/nakpanel/internal/types"
)

// PostgreSQL is a plan opt-in and consumes both a database and a unique
// principal. Recheck the effective plan under the subscription lock.
func guardHostedPostgres(ctx context.Context, tx *sql.Tx, sub, siteID, exclude int64) error {
	if sub <= 0 || siteID <= 0 {
		return ErrForbidden
	}
	var active bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sites WHERE id=$1 AND subscription_id=$2 AND status='active' AND desired_status='active' AND removal_state='none')`, siteID, sub).Scan(&active); err != nil {
		return err
	}
	if !active {
		return ErrForbidden
	}
	policy, err := quota.EffectiveSitePolicyTx(ctx, tx, siteID)
	if err != nil {
		return err
	}
	if !policy.Permissions.Databases || !policy.Permissions.PostgreSQL {
		return ErrForbidden
	}
	var count int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM databases WHERE subscription_id=$1 AND id<>$2 AND status<>'failed'", sub, exclude).Scan(&count); err != nil {
		return err
	}
	for _, limit := range []int{policy.Resources.MaxDatabases, policy.Resources.MaxDatabaseUsers} {
		if limit >= 0 && count >= limit {
			return quota.ErrExceeded
		}
	}
	return nil
}

func (s *SQLDatabaseStatusStore) ConfirmPostgresJob(ctx context.Context, a CreateDatabaseArgs) (bool, error) {
	if s == nil || s.db == nil {
		return false, ErrForbidden
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var sub, site int64
	var status string
	if err = tx.QueryRowContext(ctx, "SELECT subscription_id,COALESCE(site_id,0),status FROM databases WHERE id=$1 AND engine='pgsql' AND db_name=$2 AND db_user=$3", a.DatabaseID, a.DBName, a.DBUser).Scan(&sub, &site, &status); err != nil {
		return false, err
	}
	if status == "active" {
		return false, nil
	}
	if _, err = lockActiveSubscriptionLimits(ctx, tx, sub); err != nil {
		return false, err
	}
	if err = guardHostedPostgres(ctx, tx, sub, site, a.DatabaseID); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func hostedTargets(ctx context.Context, tx *sql.Tx, sub int64, names []string) ([]hostpg.Target, error) {
	if len(names) == 0 {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, "SELECT id,db_name,db_user FROM databases WHERE subscription_id=$1 AND engine='pgsql' AND status='active' ORDER BY id", sub)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keep := map[string]bool{}
	for _, name := range names {
		keep[name] = true
	}
	var out []hostpg.Target
	for rows.Next() {
		var t hostpg.Target
		if err := rows.Scan(&t.DatabaseID, &t.Name, &t.Principal); err != nil {
			return nil, err
		}
		if t.Validate() != nil {
			return nil, errors.New("invalid hosted database binding")
		}
		if keep[t.Name] {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

func (m *Manager) postgresAvailable(ctx context.Context, r types.CreateDatabaseReq) error {
	if r.SiteID <= 0 || m.capabilities == nil {
		return ErrForbidden
	}
	caps, err := m.capabilities.RuntimeCapabilities(ctx)
	if err != nil || !caps.PostgreSQLAvailable {
		return errors.New("hosted PostgreSQL is unavailable")
	}
	return nil
}
