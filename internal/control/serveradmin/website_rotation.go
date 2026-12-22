package serveradmin

import (
	"context"
	"database/sql"
	"errors"
)

// WebsiteRotation is independent of encrypted server and incremental backups.
// No applied policy means no automatic removal.
type WebsiteRotation struct {
	Enabled  bool
	Revision int64
}

var ErrRotationChanged = errors.New("website rotation policy changed")

func (m *Manager) WebsiteRotation(ctx context.Context) (WebsiteRotation, error) {
	var p WebsiteRotation
	err := m.store.db.QueryRowContext(ctx, `SELECT applied='{"enabled":true}'::jsonb AND convergence_status='applied' AND desired_revision=applied_revision,desired_revision
 FROM server_settings WHERE category='website_rotation'`).Scan(&p.Enabled, &p.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return WebsiteRotation{}, nil
	}
	return p, err
}

func (m *Manager) SetWebsiteRotation(ctx context.Context, actor int64, enabled bool, revision int64) error {
	tx, err := m.store.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize the initial opt-in as well as edits from multiple browser tabs.
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('website_rotation',0))"); err != nil {
		return err
	}
	var current int64
	err = tx.QueryRowContext(ctx, "SELECT desired_revision FROM server_settings WHERE category='website_rotation' FOR UPDATE").Scan(&current)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if current != revision {
		return ErrRotationChanged
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO server_settings(category,desired,applied,desired_revision,applied_revision,convergence_status,updated_by_user_id)
 VALUES('website_rotation',jsonb_build_object('enabled',$1::boolean),jsonb_build_object('enabled',$1::boolean),$2,$2,'applied',$3)
 ON CONFLICT(category) DO UPDATE SET desired=excluded.desired,applied=excluded.applied,desired_revision=$2,applied_revision=$2,updated_by_user_id=$3,updated_at=now(),convergence_status='applied'`, enabled, current+1, actor)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO audit_events(actor_user_id,action,target_type,target_id,metadata)
 VALUES($1,'backup.rotation_changed','server',1,jsonb_build_object('enabled',$2::boolean,'revision',$3::bigint))`, actor, enabled, current+1)
	if err != nil {
		return err
	}
	return tx.Commit()
}
