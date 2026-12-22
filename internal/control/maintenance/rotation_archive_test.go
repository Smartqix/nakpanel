package maintenance

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nakroteck/nakpanel/internal/agent/ops"
	"github.com/nakroteck/nakpanel/internal/control/serveradmin"
	"github.com/nakroteck/nakpanel/internal/testutil/removaldb"
	"github.com/nakroteck/nakpanel/internal/types"
)

// Use the real archive writer, checksum reader, and unlink implementation,
// with a private archive root and the disposable PostgreSQL schema.
type archiveAgent struct {
	*ops.BackupDownloadReader
	deleter *ops.DeleteBackupProvisioner
}

func (a archiveAgent) DeleteBackup(ctx context.Context, req types.DeleteBackupReq) (types.Response, error) {
	_, err := a.deleter.DeleteBackup(ctx, req)
	return types.Response{OK: err == nil}, err
}

func TestRotationVerifiesArchiveBeforeUnlink(t *testing.T) {
	ctx := context.Background()
	db, _, _ := confirmedBackupFixture(t)
	root := t.TempDir()
	dir := filepath.Join(root, "archives")
	home := filepath.Join(root, "home")
	doc := filepath.Join(home, "npdemo", "public_html")
	if err := os.MkdirAll(doc, 0755); err != nil {
		t.Fatal(err)
	}
	agent := archiveAgent{ops.NewBackupDownloadReader(dir), ops.NewDeleteBackupProvisioner(dir)}
	writer := ops.NewBackupProvisioner(ops.BackupProvisionerOptions{HomeRoot: home, OutputDir: dir})
	site := removaldb.Site(t, db, 1, "rotate.test", nil)
	service := NewService(db, nil, agent)
	manager := serveradmin.NewManager(serveradmin.NewStore(db, nil), nil, nil)
	if err := manager.SetWebsiteRotation(ctx, 1, true, 0); err != nil {
		t.Fatal(err)
	}
	rotationExec(t, db, "UPDATE subscription_entitlements SET max_backups=24,backup_storage_mb=4096,backup_retention_days=7,allow_backups=true WHERE subscription_id=1")
	var files []string
	for _, age := range []int{9, 2} {
		if err := os.WriteFile(filepath.Join(doc, "index.html"), []byte{byte(age)}, 0644); err != nil {
			t.Fatal(err)
		}
		archive, err := writer.CreateBackup(ctx, types.CreateBackupReq{Domain: "rotate.test", Username: "npdemo", Docroot: doc})
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, archive.ArchivePath)
		rotationExec(t, db, `INSERT INTO backups(owner_user_id,customer_id,subscription_id,site_id,target_kind,target_name,status,archive_path,size_bytes,checksum_sha256,completed_at,scheduled_for)
 SELECT owner_user_id,customer_id,subscription_id,id,'site',domain,'active',$2,$3,$4,now()-$5::int*interval '1 day',current_date-$5::int FROM sites WHERE id=$1`, site, archive.ArchivePath, archive.SizeBytes, archive.SHA256, age)
	}
	good, err := os.ReadFile(files[1])
	if err != nil {
		t.Fatal(err)
	}
	damaged := append([]byte(nil), good...)
	damaged[len(damaged)-1] ^= 1
	if err = os.WriteFile(files[1], damaged, 0600); err != nil {
		t.Fatal(err)
	}
	sweep := func() error { return NewPruneBackupsWorker(service).Work(ctx, nil) }
	if err = sweep(); err == nil {
		t.Fatal("corrupt replacement passed verification")
	}
	if _, err = os.Stat(files[0]); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(files[1], good, 0600); err != nil {
		t.Fatal(err)
	}
	if err = sweep(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(files[0]); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("expired archive remains", err)
	}
	if _, err = os.Stat(files[1]); err != nil {
		t.Fatal(err)
	}
}
