package filemanager

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"io"
	"strings"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/types"
)

var ErrMigrationChecksum = errors.New("migration archive checksum mismatch")

type migrationStore interface {
	withMigrationTarget(context.Context, auth.SessionUser, Site, string, int64, func() error) error
}

func (m *Manager) StageMigration(ctx context.Context, actor auth.SessionUser, id int64, domain, digest string, archive io.Reader) error {
	if actor.Role != auth.RoleAdmin || actor.ID <= 0 {
		return ErrForbidden
	}
	if m == nil || m.agent == nil {
		return ErrUnavailable
	}
	store, ok := m.store.(migrationStore)
	if !ok {
		return ErrUnavailable
	}
	site, err := m.Site(ctx, actor, id)
	if err != nil {
		return err
	}
	if domain != site.Domain || site.Status != "active" || site.SubscriptionID <= 0 || site.CustomerID <= 0 {
		return ErrForbidden
	}
	if len(digest) != 64 {
		return ErrMigrationChecksum
	}
	opCtx, cancel := context.WithTimeout(ctx, bulkFileOperationTimeout)
	defer cancel()
	hash := sha256.New()
	token, size, err := m.StageUpload(opCtx, io.TeeReader(io.LimitReader(archive, (32<<20)+1), hash))
	if err != nil {
		return err
	}
	defer m.CleanupTransfer(token)
	if size <= 0 || size > 32<<20 {
		return ErrTooLarge
	}
	if hex.EncodeToString(hash.Sum(nil)) != digest {
		return ErrMigrationChecksum
	}
	return store.withMigrationTarget(opCtx, actor, site, digest, size, func() error {
		_, err := m.agent.ImportFileTransfer(opCtx, types.FileTransferImportReq{SiteID: id, Username: site.Username, Domain: domain, TransferToken: token, MigrationSHA256: digest})
		if err != nil && strings.Contains(err.Error(), "already exists") {
			return ErrConflict
		}
		return err
	})
}
func (s *SQLStore) withMigrationTarget(ctx context.Context, actor auth.SessionUser, site Site, digest string, size int64, stage func() error) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = quota.LockMigrationTargetTx(ctx, tx, site.ID, site.SubscriptionID, site.CustomerID, site.Domain, site.Username); err != nil {
		return ErrForbidden
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO audit_events(actor_user_id,customer_id,subscription_id,action,target_type,target_id,metadata)
 VALUES ($1,$2,$3,'migration.stage','site',$4,jsonb_build_object('sha256',$5::text,'bytes',$6::bigint,'directory',$7::text))`, actor.ID, site.CustomerID, site.SubscriptionID, site.ID, digest, size, "migration-"+digest[:16]); err != nil {
		return err
	}
	if err = stage(); err != nil {
		return err
	}
	return tx.Commit()
}
