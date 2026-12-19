package provision

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"time"
	"unicode"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	controlquota "github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/types"
)

// BackupFileSource identifies an immutable website archive without exposing its
// physical location or any database configuration to the browser.
type BackupFileSource struct {
	ID, SubscriptionID, CustomerID, SiteID, Size int64
	Domain, SHA256                               string
	CreatedAt                                    time.Time
}

func (m *Manager) BackupFileSourceFor(ctx context.Context, actor auth.SessionUser, id int64) (BackupFileSource, error) {
	var b BackupFileSource
	if err := m.canManageBackup(ctx, actor, id); err != nil {
		return b, err
	}
	r, ok := m.phase6Repo.(*SQLPhase6Repository)
	if !ok || r.db == nil || m.backupReader == nil {
		return b, errors.New("backup management is unavailable")
	}
	err := r.db.QueryRowContext(ctx, `SELECT id,subscription_id,customer_id,COALESCE(site_id,0),size_bytes,target_name,checksum_sha256,created_at
 FROM backups WHERE id=$1 AND status='active' AND archive_path<>'' AND checksum_sha256 ~ '^[a-f0-9]{64}$'`, id).Scan(&b.ID, &b.SubscriptionID, &b.CustomerID, &b.SiteID, &b.Size, &b.Domain, &b.SHA256, &b.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return BackupFileSource{}, ErrForbidden
	}
	if err != nil {
		return BackupFileSource{}, err
	}
	if err = m.backupRemovalAccess(ctx, actor, b.SubscriptionID, []int64{id}); err != nil {
		return BackupFileSource{}, err
	}
	return b, nil
}

func BackupFilePathValid(name string) bool {
	if name == "." || len(name) > 4096 || !fs.ValidPath(name) || strings.Contains(name, "\\") || strings.IndexFunc(name, func(c rune) bool { return unicode.IsControl(c) || unicode.Is(unicode.Cf, c) }) >= 0 {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if len(part) > 255 || strings.TrimSpace(part) != part {
			return false
		}
	}
	return true
}

// The archive has already been fully verified and a single file staged. Hold
// the same mutation locks as full recovery only during the final publication.
func (m *Manager) RestoreMissingBackupFileFor(ctx context.Context, actor auth.SessionUser, source BackupFileSource, name, token string, size int64) error {
	if !BackupFilePathValid(name) || size < 0 || source.SiteID <= 0 {
		return ErrForbidden
	}
	current, err := m.BackupFileSourceFor(ctx, actor, source.ID)
	if err != nil {
		return err
	}
	if current != source {
		return ErrBackupPreviewChanged
	}
	if err = m.canManageDomain(ctx, actor, source.Domain); err != nil {
		return err
	}
	agent, ok := m.backupReader.(interface {
		ImportFileTransfer(context.Context, types.FileTransferImportReq) (types.FileMutationResult, error)
	})
	if !ok {
		return errors.New("file recovery is unavailable")
	}
	r := m.phase6Repo.(*SQLPhase6Repository)
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = controlquota.LockSiteMutationTx(ctx, tx, source.SiteID); err != nil {
		return err
	}
	b, err := selectRestorableBackupTarget(ctx, tx, source.ID, source.SiteID)
	if err != nil {
		return err
	}
	if b.domain != source.Domain || b.subscriptionID != source.SubscriptionID || b.sha256 != source.SHA256 {
		return ErrBackupPreviewChanged
	}
	if err = m.backupRemovalAccess(ctx, actor, b.subscriptionID, []int64{source.ID}); err != nil {
		return err
	}
	policy, err := controlquota.EffectiveSitePolicyTx(ctx, tx, b.siteID)
	if err != nil {
		return err
	}
	if !policy.Permissions.Hosting || !policy.Permissions.Backups || !policy.Backups.Enabled {
		return ErrForbidden
	}
	var busy bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM restore_runs rr JOIN backups b ON rr.backup_id=b.id WHERE b.subscription_id=$1 AND rr.target_name=$2 AND rr.status='pending')`, b.subscriptionID, b.domain).Scan(&busy)
	if err != nil {
		return err
	}
	if busy {
		return ErrBackupBusy
	}
	metadata, _ := json.Marshal(map[string]any{"backup_id": b.backupID, "path": name, "size_bytes": size, "overwrite": false})
	if _, err = tx.ExecContext(ctx, `INSERT INTO audit_events(actor_user_id,customer_id,subscription_id,action,target_type,target_id,metadata) VALUES($1,$2,$3,'backup.file_restored','site',$4,$5::jsonb)`, actor.ID, source.CustomerID, b.subscriptionID, b.siteID, metadata); err != nil {
		return err
	}
	_, err = agent.ImportFileTransfer(ctx, types.FileTransferImportReq{SiteID: b.siteID, Username: b.username, Domain: b.domain, Destination: name, TransferToken: token, Overwrite: false, BackupRecovery: true})
	if err != nil {
		return err
	}
	return tx.Commit()
}
