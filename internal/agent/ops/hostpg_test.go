package ops

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"

	"github.com/nakroteck/nakpanel/internal/hostpg"
)

func TestBackupHostedPostgresOwnership(t *testing.T) {
	target := hostpg.Target{DatabaseID: 4, Name: "appdb", Principal: "appuser"}
	names := []string{"appdb"}
	if _, err := pgBindings(names, []hostpg.Target{target, target}); err == nil {
		t.Fatal("duplicate accepted")
	}
	if _, err := pgBindings([]string{"unrelated"}, []hostpg.Target{target}); err == nil {
		t.Fatal("foreign target accepted")
	}
	archive := filepath.Join(t.TempDir(), "site.tar.gz")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	manifest := []byte(`{"databases":["appdb"],"hosting_postgresql":[{"database_id":4,"name":"appdb","principal":"appuser"}]}`)
	if err = writeTarFile(tw, "manifest.json", manifest, 0600); err != nil {
		t.Fatal(err)
	}
	if err = writeTarFile(tw, "databases/appdb.pgdump", []byte("PGDMPfixture"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, closeFile := range []func() error{tw.Close, gz.Close, f.Close} {
		if err = closeFile(); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err = extractRestoreArchive(archive, t.TempDir(), names, nil); err == nil {
		t.Fatal("wrong engine accepted")
	}
	bindings := map[string]hostpg.Target{"appdb": target}
	if _, dumps, err := extractRestoreArchive(archive, t.TempDir(), names, bindings); err != nil || len(dumps) != 1 {
		t.Fatal("valid target", err)
	}
	target.DatabaseID++
	bindings["appdb"] = target
	if _, _, err = extractRestoreArchive(archive, t.TempDir(), names, bindings); err == nil {
		t.Fatal("name reuse accepted")
	}
}
