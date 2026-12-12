package serveradmin

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"syscall"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/operations"
	"github.com/nakroteck/nakpanel/internal/types"
	"github.com/robfig/cron/v3"
)

// Separate a current verified backup from configuration and local connectivity.
// Only a completed restore drill can establish recoverability.
func RecoveryStatus(destinations []BackupDestination, key bool, now time.Time) (string, string) {
	if !key {
		return "Key required", "Generate an archive key and save it offline before starting a backup."
	}
	remote, withMail := false, false
	for _, d := range destinations {
		if !d.Enabled || (d.Kind != "s3" && d.Kind != "sftp") {
			continue
		}
		remote = true
		if !d.IncludeMailData {
			continue
		}
		withMail = true
		if d.LastSucceededAt != nil && !d.LastSucceededAt.After(now) && d.LastError == "" && !backupOverdue(d, now) {
			return "Remote copy verified", "Readback passed for " + d.Name + ". Keep the key separately and rehearse a fresh-host restore."
		}
	}
	if !remote {
		return "Remote copy needed", "Schedule an S3 or SFTP destination on independent storage. A local archive shares the server’s failure risk."
	}
	if !withMail {
		return "Mail excluded", "Enable mail data on a remote destination and run a new backup."
	}
	return "Verification needed", "Review the latest error, test the destination and run a backup. Wait for verified readback."
}

func backupOverdue(d BackupDestination, now time.Time) bool {
	schedule, err := cron.ParseStandard(d.ScheduleCron)
	if err != nil {
		return true
	}
	anchor := d.CreatedAt
	if d.LastSucceededAt != nil {
		anchor = *d.LastSucceededAt
	}
	return now.After(schedule.Next(anchor).Add(12 * time.Hour))
}

func validateReadback(c types.CreateServerBackupResult, v types.VerifyServerBackupResult, mail bool) error {
	if !v.PgRestoreListOK || v.Entries <= 0 || v.Entries != c.Entries || v.Bytes <= 0 || v.Bytes != c.SizeBytes || c.MailIncluded != mail {
		return errors.New("archive readback did not confirm size, entries, database catalog and requested mail coverage")
	}
	return nil
}

// Run independently of whether any backup destination has been configured.
func monitorRecovery(ctx context.Context, db *sql.DB, destinations []BackupDestination, key bool, now time.Time) error {
	var warnings []string
	for _, path := range []string{"/", "/home", "/var/lib/nakpanel"} {
		var stats syscall.Statfs_t
		if err := syscall.Statfs(path, &stats); err != nil {
			warnings = append(warnings, "Cannot measure "+path)
			continue
		}
		if lowCapacity(uint64(stats.Bavail), uint64(stats.Blocks)) {
			warnings = append(warnings, path+" has 10% or less available space")
		}
		if lowCapacity(uint64(stats.Ffree), uint64(stats.Files)) {
			warnings = append(warnings, path+" has 10% or fewer free inodes")
		}
	}
	var stalled bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM river_job
 WHERE state IN ('available','retryable','scheduled') AND scheduled_at<now()-interval '15 minutes')`).Scan(&stalled); err != nil {
		return err
	}
	if stalled {
		warnings = append(warnings, "A queued job is over 15 minutes past due")
	}
	for _, dest := range destinations {
		if !dest.Enabled {
			continue
		}
		switch {
		case !key:
			warnings = append(warnings, "Backup schedule blocked by unavailable key")
		case backupOverdue(dest, now):
			warnings = append(warnings, fmt.Sprintf("%s has no verified backup within the schedule and 12-hour run window", dest.Name))
		}
		if !key {
			break
		}
	}
	return syncRecoveryAlert(ctx, db, strings.Join(warnings, ". "))
}

func lowCapacity(free, total uint64) bool { return total > 0 && free <= total/10 }

func syncRecoveryAlert(ctx context.Context, db *sql.DB, detail string) error {
	return SyncHealthAlert(ctx, db, "maintenance:recovery-monitor", "Server recovery needs attention", detail)
}

// SyncHealthAlert opens one incident per monitor and resolves it on recovery.
func SyncHealthAlert(ctx context.Context, db *sql.DB, dedupe, title, detail string) error {
	if detail == "" {
		_, err := db.ExecContext(ctx, "UPDATE notifications SET resolved_at=now(),updated_at=now() WHERE dedupe_key=$1 AND resolved_at IS NULL", dedupe)
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRowContext(ctx, `INSERT INTO notifications(kind,severity,title,body,dedupe_key)
 VALUES('maintenance_failed','critical',$3,$1,$2)
 ON CONFLICT(dedupe_key) WHERE resolved_at IS NULL DO UPDATE SET body=EXCLUDED.body,updated_at=now()
 WHERE notifications.body IS DISTINCT FROM EXCLUDED.body RETURNING id`, detail, dedupe, title).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = operations.EnqueueNotificationTx(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}
