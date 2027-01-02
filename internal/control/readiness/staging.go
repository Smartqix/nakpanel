package readiness

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// RecordStage binds the operator's page, login and form checks to one copy
// and one maintenance window. A failed rehearsal supersedes a previous pass.
func RecordStage(ctx context.Context, db *sql.DB, copyID int64, kind, slug, version, actor, ref string, pass bool, observed, start time.Time) error {
	now := time.Now()
	if copyID <= 0 || (kind != "plugin" && kind != "theme") || !identifier.MatchString(slug) || !identifier.MatchString(version) || !identifier.MatchString(actor) || !identifier.MatchString(ref) || observed.IsZero() || observed.After(now) || (pass && (start.Before(observed.Add(-time.Minute)) || start.After(observed.Add(24*time.Hour)))) {
		return errors.New("invalid staging report or maintenance window")
	}
	result, err := db.ExecContext(ctx, `INSERT INTO production_staging (copy_id,kind,slug,version,actor,reference,result,checked_at,starts_at)
 SELECT s.id,$2,$3,$4,$5,$6,$7,$8,$9 FROM staging_operations s
 JOIN wordpress_instances w ON w.site_id=s.target_site_id
 WHERE s.id=$1 AND s.direction='copy_to_staging' AND s.include_database AND s.status='succeeded' AND s.finished_at<=$8
 AND (NOT $7 OR (w.observed_state='healthy' AND w.convergence_status='in_sync' AND w.desired_state='present' AND w.checksum_status='valid'
 AND w.last_scanned_at BETWEEN s.finished_at AND $8
 AND EXISTS(SELECT FROM jsonb_array_elements(CASE WHEN $2='plugin' THEN w.plugins ELSE w.themes END) item WHERE item->>'slug'=$3 AND item->>'version'=$4 AND item->>'status'='active')))
 ON CONFLICT(copy_id,kind,slug,version) DO UPDATE SET actor=excluded.actor,reference=excluded.reference,result=excluded.result,checked_at=excluded.checked_at,starts_at=excluded.starts_at
 WHERE production_staging.checked_at<excluded.checked_at`, copyID, kind, slug, version, actor, ref, pass, observed, start)
	if err != nil {
		return err
	}
	if count, _ := result.RowsAffected(); count != 1 {
		return errors.New("verify the completed database clone, refreshed component and report time")
	}
	return nil
}
