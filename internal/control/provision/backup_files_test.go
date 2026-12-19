package provision

import (
	"context"
	"errors"
	"testing"

	"github.com/nakroteck/nakpanel/internal/types"
)

type missingBackupAgent struct {
	backupReaderFixture
	call types.FileTransferImportReq
}

func (a *missingBackupAgent) ImportFileTransfer(_ context.Context, req types.FileTransferImportReq) (types.FileMutationResult, error) {
	a.call = req
	return types.FileMutationResult{}, nil
}
func TestBackupFileRestorePostgres(t *testing.T) {
	db, m, actor, live, retained := backupManagerFixture(t)
	a := &missingBackupAgent{}
	m.backupReader = a
	ctx := t.Context()
	b, err := m.BackupFileSourceFor(ctx, actor, live)
	if err != nil {
		t.Fatal(err)
	}
	r, err := m.BackupFileSourceFor(ctx, actor, retained)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.RestoreMissingBackupFileFor(ctx, actor, r, "file", "upload", 1); !errors.Is(err, ErrForbidden) {
		t.Fatal("retained backup", err)
	}
	stale := b
	stale.SiteID++
	if err = m.RestoreMissingBackupFileFor(ctx, actor, stale, "file", "upload", 1); !errors.Is(err, ErrBackupPreviewChanged) {
		t.Fatal("stale backup", err)
	}
	if err = m.RestoreMissingBackupFileFor(ctx, actor, b, "../outside", "upload", 1); !errors.Is(err, ErrForbidden) || a.call.SiteID != 0 {
		t.Fatal(err, a.call)
	}
	if err = m.RestoreMissingBackupFileFor(ctx, actor, b, "images/photo.png", "upload", 1); err != nil {
		t.Fatal(err)
	}
	if a.call.Overwrite || a.call.SiteID != b.SiteID || a.call.Domain != "primary.test" || a.call.Destination != "images/photo.png" {
		t.Fatal(a.call)
	}
	var count int
	if err = db.QueryRow("SELECT count(*) FROM audit_events WHERE action='backup.file_restored' AND target_id=$1", b.SiteID).Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}
