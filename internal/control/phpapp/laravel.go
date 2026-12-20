package phpapp

import (
	"context"
	"database/sql"
	"errors"

	"github.com/nakroteck/nakpanel/internal/types"
)

// Bind the approval to a specific backup of the configured local database.
// Repeat the check after queueing to catch expiry, pruning and binding changes.
func migrationBackup(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, spec types.PHPApplicationSpec, commit string, backupID int64) (int64, error) {
	if spec.FrameworkProfile != types.PHPFrameworkLaravel || spec.PublicPath != "public" || !resolvedRevisionPattern.MatchString(commit) {
		return 0, errors.New("Laravel migrations require the public web root and a full reviewed commit hash")
	}
	return candidateMigrationBackup(ctx, db, spec, backupID)
}

// Show the exact recovery point eligible for approval. The form must return
// this ID and queueing and dispatch recheck its age, scope and bindings.
func candidateMigrationBackup(ctx context.Context, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, spec types.PHPApplicationSpec, backupID int64) (int64, error) {
	var id int64
	err := db.QueryRowContext(ctx, `SELECT b.id FROM backups b
 JOIN php_environment_bindings binding ON binding.application_id=$1 AND binding.name='DB_DATABASE'
 JOIN databases d ON d.subscription_id=b.subscription_id AND d.site_id=b.site_id AND d.engine IN ('mariadb','mysql') AND d.db_name=binding.plain_value AND d.status='active'
 WHERE b.subscription_id=$2 AND b.site_id=$3 AND b.status='active' AND b.size_bytes>0
 AND b.archive_path<>'' AND b.checksum_sha256 ~ '^[0-9a-f]{64}$'
 AND b.completed_at BETWEEN now()-interval '1 hour' AND now()
 AND d.db_name=ANY(b.database_names) AND ($4::bigint=0 OR b.id=$4)
 AND EXISTS(SELECT 1 FROM php_environment_bindings WHERE application_id=$1 AND name='DB_HOST' AND plain_value IN ('localhost','127.0.0.1','::1'))
 AND EXISTS(SELECT 1 FROM php_environment_bindings WHERE application_id=$1 AND name='DB_CONNECTION' AND plain_value IN ('mysql','mariadb'))
 AND NOT EXISTS(SELECT 1 FROM php_environment_bindings WHERE application_id=$1 AND (
  name IN ('DB_URL','DATABASE_URL','DB_SOCKET','APP_CONFIG_CACHE') OR (name='DB_PORT' AND plain_value IS DISTINCT FROM '3306')))
 ORDER BY b.completed_at DESC,b.id DESC LIMIT 1`, spec.ApplicationID, spec.SubscriptionID, spec.SiteID, backupID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errors.New("check local MariaDB bindings and refresh the one-hour backup for this site and database before approving migrations")
	}
	return id, err
}

func (s *SQLStore) claimMigration(ctx context.Context, args DeployPHPReleaseArgs, spec types.PHPApplicationSpec) error {
	if _, err := migrationBackup(ctx, s.db, spec, spec.RepositoryRef, args.MigrationBackupID); err != nil {
		return err
	}
	// A timeout or lost agent reply can follow a successful schema change.
	// Never dispatch the same approved migration twice.
	var id int64
	err := s.db.QueryRowContext(ctx, `UPDATE php_deployments d SET migration_claimed_at=now()
 FROM php_applications a WHERE d.id=$1 AND d.application_id=$2 AND a.id=$2 AND a.desired_revision=$3
 AND d.status='preparing' AND d.migration_backup_id=$4 AND d.migration_claimed_at IS NULL
 RETURNING d.id`, args.DeploymentID, args.ApplicationID, args.DesiredRevision, args.MigrationBackupID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("migration already dispatched or superseded, verify the database before a new deployment")
	}
	return err
}
