package provision

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/quota"
)

type IncrementalSchedule struct {
	SiteID         int64      `json:"site_id"`
	Domain         string     `json:"domain"`
	Storage        string     `json:"storage"`
	FrequencyHours int        `json:"frequency_hours"`
	Enabled        bool       `json:"enabled"`
	Revision       int64      `json:"revision"`
	NextAt         *time.Time `json:"next_at,omitempty"`
	StartedAt      *time.Time `json:"started_at,omitempty"`
	VerifiedAt     *time.Time `json:"verified_at,omitempty"`
	Status         string     `json:"status"`
	MaxSourceMB    int        `json:"max_source_mb"`
	MaxSnapshots   int        `json:"max_snapshots"`
	UsedSnapshots  int        `json:"used_snapshots"`
	LastBytes      int64      `json:"last_bytes"`
}

type IncrementalChange struct {
	SiteID         int64  `json:"site_id"`
	Revision       int64  `json:"revision"`
	Action         string `json:"action"`
	FrequencyHours int    `json:"frequency_hours"`
}

// An operator supplies the repository binding from a root-only local file.
// Never accept these fields from an HTTP handler.
type IncrementalRunner struct {
	PreviousID    string `json:"previous_id"`
	SiteID        int64  `json:"site_id"`
	RepositoryID  string `json:"repository_id"`
	DocumentRoot  string `json:"document_root"`
	Storage       string `json:"storage"`
	MaxSourceMB   int    `json:"max_source_mb"`
	MaxSnapshots  int    `json:"max_snapshots"`
	Revision      int64  `json:"revision"`
	Result        string `json:"result"`
	Snapshot      string `json:"snapshot"`
	LogicalBytes  int64  `json:"logical_bytes"`
	UsedSnapshots int    `json:"used_snapshots"`
}

var repoIDPattern = regexp.MustCompile("^[0-9a-f]{32}$")
var snapshotPattern = regexp.MustCompile("^[0-9a-f]{64}$")
var ErrIncrementalConflict = errors.New("incremental backup schedule changed, unavailable or not permitted")

func (m *Manager) incrementalDB() (*sql.DB, error) {
	r, ok := m.phase6Repo.(*SQLPhase6Repository)
	if !ok || r == nil || r.db == nil {
		return nil, ErrIncrementalConflict
	}
	return r.db, nil
}

func (m *Manager) IncrementalSchedules(ctx context.Context, actor auth.SessionUser) ([]IncrementalSchedule, error) {
	if actor.Role != auth.RoleAdmin || actor.ID <= 0 {
		return nil, ErrForbidden
	}
	db, err := m.incrementalDB()
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT site_id,site.domain,storage,frequency_hours,enabled,revision,next_at,started_at,verified_at,last_status,max_source_mb,max_snapshots,used_snapshots,last_bytes
 FROM incremental_backup_schedules b JOIN sites site ON site.id=b.site_id AND site.subscription_id=b.subscription_id AND site.customer_id=b.customer_id ORDER BY domain`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []IncrementalSchedule{}
	for rows.Next() {
		var row IncrementalSchedule
		if err = rows.Scan(&row.SiteID, &row.Domain, &row.Storage, &row.FrequencyHours, &row.Enabled, &row.Revision, &row.NextAt, &row.StartedAt, &row.VerifiedAt, &row.Status, &row.MaxSourceMB, &row.MaxSnapshots, &row.UsedSnapshots, &row.LastBytes); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func incrementalAllowed(ctx context.Context, tx *sql.Tx, id int64) (bool, error) {
	policy, err := quota.EffectiveSitePolicyTx(ctx, tx, id)
	if err != nil {
		return false, err
	}
	if !policy.Permissions.Hosting || !policy.Permissions.Backups || !policy.Permissions.IncrementalBackups || !policy.Backups.Enabled || policy.Delivery.NoWebsite() || policy.Delivery.Redirect() {
		return false, nil
	}
	var active bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sites s JOIN subscriptions sub ON sub.id=s.subscription_id AND sub.customer_id=s.customer_id
 JOIN customers c ON c.id=s.customer_id LEFT JOIN reseller_accounts r ON r.id=c.reseller_id
 WHERE s.id=$1 AND s.status='active' AND s.desired_status='active' AND s.removal_state='none' AND sub.status='active' AND c.status='active'
 AND (c.reseller_id IS NULL OR (r.status='active' AND EXISTS(SELECT 1 FROM reseller_subscriptions allocation WHERE allocation.reseller_id=r.id AND allocation.status='active'))))`, id).Scan(&active)
	return active, err
}

func incrementAudit(ctx context.Context, tx *sql.Tx, actor int64, siteID int64, action string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO audit_events(actor_user_id,actor_label,customer_id,subscription_id,action,target_type,target_id,metadata)
 SELECT NULLIF($1::bigint,0),CASE WHEN $1=0 THEN 'incremental-runner' END,customer_id,subscription_id,$2,'site',id,'{}'::jsonb FROM sites WHERE id=$3`, actor, "backup.incremental."+action, siteID)
	return err
}

func (m *Manager) ChangeIncremental(ctx context.Context, actor auth.SessionUser, input IncrementalChange) error {
	if actor.Role != auth.RoleAdmin || actor.ID <= 0 {
		return ErrForbidden
	}
	if input.SiteID <= 0 || input.Revision <= 0 {
		return ErrIncrementalConflict
	}
	db, err := m.incrementalDB()
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if input.Action != "pause" {
		if err = quota.LockSiteMutationTx(ctx, tx, input.SiteID); err != nil {
			return err
		}
		ok, e := incrementalAllowed(ctx, tx, input.SiteID)
		if e != nil {
			return e
		}
		if !ok {
			return ErrIncrementalConflict
		}
	}
	var result sql.Result
	switch input.Action {
	case "pause":
		result, err = tx.ExecContext(ctx, `UPDATE incremental_backup_schedules SET enabled=false,next_at=NULL,revision=revision+1 WHERE site_id=$1 AND revision=$2 AND enabled`, input.SiteID, input.Revision)
	case "enable", "run":
		if input.FrequencyHours != 6 && input.FrequencyHours != 24 && input.FrequencyHours != 168 {
			return ErrIncrementalConflict
		}
		result, err = tx.ExecContext(ctx, `UPDATE incremental_backup_schedules b SET enabled=true,frequency_hours=$3,revision=revision+1,next_at=now()
 FROM sites s WHERE b.site_id=$1 AND b.revision=$2 AND b.site_id=s.id AND b.subscription_id=s.subscription_id AND b.customer_id=s.customer_id
 AND b.enabled=$4 AND b.used_snapshots<b.max_snapshots AND (b.last_status!='running' OR b.started_at<now()-interval '2 hours')
 AND (NOT b.enabled OR b.next_at>now())`, input.SiteID, input.Revision, input.FrequencyHours, input.Action == "run")
	default:
		return ErrIncrementalConflict
	}
	if err != nil {
		return err
	}
	if n, _ := result.RowsAffected(); n != 1 {
		return ErrIncrementalConflict
	}
	if err = incrementAudit(ctx, tx, actor.ID, input.SiteID, input.Action); err != nil {
		return err
	}
	return tx.Commit()
}

// Per-profile systemd timers poll for work. A missed deadline stays due and the
// revision prevents a stale completion from overwriting later schedule changes.
func (m *Manager) IncrementalWorker(ctx context.Context, op string, r IncrementalRunner) (int64, error) {
	if r.SiteID <= 0 || !repoIDPattern.MatchString(r.RepositoryID) {
		return 0, ErrIncrementalConflict
	}
	db, err := m.incrementalDB()
	if err != nil {
		return 0, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if err = quota.LockSiteMutationTx(ctx, tx, r.SiteID); err != nil {
		return 0, err
	}
	var sub, customer, revision int64
	var root, domain, user string
	err = tx.QueryRowContext(ctx, `SELECT subscription_id,customer_id,document_root,domain,username FROM sites WHERE id=$1`, r.SiteID).Scan(&sub, &customer, &root, &domain, &user)
	if err != nil {
		return 0, err
	}
	if root != r.DocumentRoot || !quota.IsSharedSiteDocumentRoot(user, domain, root) {
		return 0, ErrIncrementalConflict
	}
	switch op {
	case "register", "rotate":
		if r.MaxSourceMB < 1 || r.MaxSourceMB > 102400 || r.MaxSnapshots < 1 || r.MaxSnapshots > 1000 || (r.Storage != "local" && r.Storage != "sftp") {
			return 0, ErrIncrementalConflict
		}
		if op == "rotate" {
			if !repoIDPattern.MatchString(r.PreviousID) || r.RepositoryID == r.PreviousID {
				return 0, ErrIncrementalConflict
			}
			var updated sql.Result
			updated, err = tx.ExecContext(ctx, `UPDATE incremental_backup_schedules SET repository_id=$4,storage=$5,max_source_mb=$6,max_snapshots=$7,
  started_at=NULL,verified_at=NULL,last_snapshot=NULL,last_status='waiting',used_snapshots=0,last_bytes=0,revision=revision+1
  WHERE site_id=$1 AND subscription_id=$2 AND customer_id=$3 AND repository_id=$8 AND NOT enabled
  AND (last_status!='running' OR started_at<now()-interval '2 hours')`, r.SiteID, sub, customer, r.RepositoryID, r.Storage, r.MaxSourceMB, r.MaxSnapshots, r.PreviousID)
			if err == nil {
				if n, _ := updated.RowsAffected(); n != 1 {
					return 0, ErrIncrementalConflict
				}
			}
			break
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO incremental_backup_schedules(site_id,subscription_id,customer_id,repository_id,storage,max_source_mb,max_snapshots)
 VALUES($1,$2,$3,$4,$5,$6,$7)`, r.SiteID, sub, customer, r.RepositoryID, r.Storage, r.MaxSourceMB, r.MaxSnapshots)
	case "claim":
		var due bool
		err = tx.QueryRowContext(ctx, `SELECT enabled AND next_at<=now() AND (last_status!='running' OR started_at<now()-interval '2 hours')
 FROM incremental_backup_schedules WHERE site_id=$1 AND repository_id=$2 AND subscription_id=$3 AND customer_id=$4 AND storage=$5 AND max_source_mb=$6 AND max_snapshots=$7 FOR UPDATE`, r.SiteID, r.RepositoryID, sub, customer, r.Storage, r.MaxSourceMB, r.MaxSnapshots).Scan(&due)
		if err != nil || !due {
			return 0, err
		}
		allowed, e := incrementalAllowed(ctx, tx, r.SiteID)
		if e != nil {
			return 0, e
		}
		if !allowed {
			op = "blocked"
			_, err = tx.ExecContext(ctx, `UPDATE incremental_backup_schedules SET enabled=false,next_at=NULL,last_status='blocked',revision=revision+1 WHERE site_id=$1`, r.SiteID)
		} else {
			err = tx.QueryRowContext(ctx, `UPDATE incremental_backup_schedules SET last_status='running',started_at=now(),revision=revision+1,
 next_at=now()+make_interval(hours=>frequency_hours) WHERE site_id=$1 RETURNING revision`, r.SiteID).Scan(&revision)
		}
	case "finish":
		if r.Result != "verified" && r.Result != "failed" && r.Result != "capacity" {
			return 0, ErrIncrementalConflict
		}
		if r.Result == "verified" && (!snapshotPattern.MatchString(r.Snapshot) || r.UsedSnapshots < 1 || r.LogicalBytes < 0) {
			return 0, ErrIncrementalConflict
		}
		op = r.Result
		var result sql.Result
		result, err = tx.ExecContext(ctx, `UPDATE incremental_backup_schedules SET last_status=$6,revision=revision+1,
 verified_at=CASE WHEN $6='verified' THEN now() ELSE verified_at END,last_snapshot=CASE WHEN $6='verified' THEN $7 ELSE last_snapshot END,
 last_bytes=CASE WHEN $6='verified' THEN $8::bigint ELSE last_bytes END,used_snapshots=CASE WHEN $6='verified' THEN $9::int ELSE used_snapshots END,
 enabled=enabled AND $6!='capacity' AND ($6!='verified' OR $9<max_snapshots),
 next_at=CASE WHEN $6='capacity' OR ($6='verified' AND $9=max_snapshots) THEN NULL ELSE next_at END
 WHERE site_id=$1 AND repository_id=$2 AND subscription_id=$3 AND customer_id=$4 AND last_status='running'
 AND (revision=$5 OR (NOT enabled AND revision=$5+1)) AND ($6!='verified' OR ($9>used_snapshots AND $9<=max_snapshots AND $8<=max_source_mb::bigint*1048576))`, r.SiteID, r.RepositoryID, sub, customer, r.Revision, r.Result, r.Snapshot, r.LogicalBytes, r.UsedSnapshots)
		if err == nil {
			if n, _ := result.RowsAffected(); n != 1 {
				return 0, ErrIncrementalConflict
			}
		}
	default:
		return 0, ErrIncrementalConflict
	}
	if err != nil {
		return 0, err
	}
	if err = incrementAudit(ctx, tx, 0, r.SiteID, op); err != nil {
		return 0, err
	}
	return revision, tx.Commit()
}
