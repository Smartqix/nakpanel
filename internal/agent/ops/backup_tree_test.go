package ops

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/types"
)

func TestBackupTreeLinksAndRecovery(t *testing.T) {
	if safeWebsiteLink("public/storage", "link/../../escape") {
		t.Fatal("unsafe parent traversal after a link")
	}
	home := t.TempDir()
	root := filepath.Join(home, "npdemo", "public_html")
	storage := filepath.Join(root, "storage", "app", "public")
	for _, dir := range []string{storage, filepath.Join(root, "public")} {
		if err := os.MkdirAll(dir, 0750); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(storage, "image.png")
	if err := os.WriteFile(file, []byte("image"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../storage/app/public", filepath.Join(root, "public", "storage")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(root, "image.png")); err != nil {
		t.Fatal(err)
	}
	p := NewBackupProvisioner(BackupProvisionerOptions{HomeRoot: home, OutputDir: t.TempDir()})
	req := types.CreateBackupReq{Domain: "website.test", Username: "npdemo", Docroot: root}
	b, err := p.CreateBackup(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	dst := t.TempDir()
	if _, _, err = extractRestoreArchive(b.ArchivePath, dst, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err = os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"public/storage/image.png", "image.png"} {
		v, e := os.ReadFile(filepath.Join(dst, rel))
		if e != nil || string(v) != "image" {
			t.Fatal(rel, e)
		}
	}
	if err = os.MkdirAll(root, 0750); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink("../../private", filepath.Join(root, "outside")); err != nil {
		t.Fatal(err)
	}
	if _, err = p.CreateBackup(t.Context(), req); err == nil {
		t.Fatal("external link was accepted")
	}
	if err = os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(dst, root); err != nil {
		t.Fatal(err)
	}
	if _, err = p.CreateBackup(t.Context(), req); err == nil {
		t.Fatal("linked root was accepted")
	}
}

func TestBackupFilePublishNeverOverwritesAndKeepsSecretsPrivate(t *testing.T) {
	m, username, root := testFileManager(t)
	token := "upload-0123456789abcdef0123456789abcdef"
	if err := os.WriteFile(filepath.Join(m.transferDir, token), []byte("backup"), 0600); err != nil {
		t.Fatal(err)
	}
	req := types.FileTransferImportReq{Username: username, TransferToken: token, Destination: "wp-config.php", BackupRecovery: true}
	if _, err := m.ImportTransfer(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(root, req.Destination)
	info, err := os.Stat(name)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	id, err := m.identity(0, username, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = publishOwnedFile(t.Context(), name, strings.NewReader("overwrite"), 0600, id, false); !errors.Is(err, errFileConflict) {
		t.Fatal(err)
	}
	data, err := os.ReadFile(name)
	if err != nil || string(data) != "backup" {
		t.Fatal(string(data), err)
	}
}
