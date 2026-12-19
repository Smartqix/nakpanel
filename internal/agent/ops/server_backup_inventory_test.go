package ops

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/nakroteck/nakpanel/internal/backup"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestServerBackupTreesIncludeNginxPolicyZones(t *testing.T) {
	if !slices.Contains(serverBackupTrees, "/etc/nginx/conf.d") {
		t.Fatal("server backup omits nginx policy-zone definitions required by restored vhosts")
	}
}

func TestServerBackupArchivesValkeyUnit(t *testing.T) {
	root := t.TempDir()
	cache := filepath.Join(root, "nakpanel-valkey@12.service")
	cacheData := renderValkeyUnit(types.EnsureValkeyReq{SubscriptionID: 12, MemoryMB: 64, CPUPercent: 25, ProcessLimit: 64}, "1200", "1200")
	if err := os.WriteFile(cache, []byte(cacheData), 0644); err != nil {
		t.Fatal(err)
	}
	units, err := collectNakpanelUnits(root)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(units, cache) {
		t.Fatalf("backup inventory loses cache unit: %v", units)
	}
	key := make([]byte, 32)
	var encrypted bytes.Buffer
	writer, err := backup.NewArchiveWriter(&encrypted, key)
	if err != nil {
		t.Fatal(err)
	}
	for _, unit := range units {
		if err := writer.AddTreeMapped(unit, "/etc/systemd/system/"+filepath.Base(unit), nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	reader, err := backup.NewArchiveReader(bytes.NewReader(encrypted.Bytes()), key)
	if err != nil {
		t.Fatal(err)
	}
	archived := map[string]string{}
	for {
		header, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		archived[header.Name] = string(data)
	}
	if err := reader.Finish(); err != nil {
		t.Fatal(err)
	}
	if archived["files/etc/systemd/system/nakpanel-valkey@12.service"] != cacheData {
		t.Fatal("cache unit did not survive encrypted archive")
	}
}

func TestServerBackupKeepsDatabaseManagerLocal(t *testing.T) {
	root := t.TempDir()
	wants := filepath.Join(root, "multi-user.target.wants")
	if err := os.Mkdir(wants, 0755); err != nil {
		t.Fatal(err)
	}
	for _, unit := range []string{"nakpanel-database-manager.service", "nakpanel-database-manager-http.service", "nakpanel-valkey@42.service"} {
		if err := os.Symlink("../"+unit, filepath.Join(wants, unit)); err != nil {
			t.Fatal(err)
		}
	}
	units, err := collectNakpanelUnits(root)
	if err != nil || !slices.Equal(units, []string{filepath.Join(wants, "nakpanel-valkey@42.service")}) {
		t.Fatalf("unexpected enablement inventory: %v %v", units, err)
	}
	if !slices.Contains(serverBackupExcluded, "/etc/nakpanel/database-manager.key") {
		t.Fatal("missing bridge key exclusion")
	}
	config := t.TempDir()
	for _, name := range []string{"database-manager.key", "secret-keys.json"} {
		if err := os.WriteFile(filepath.Join(config, name), []byte("fixture"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	writer, err := backup.NewArchiveWriter(&buf, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if err = writer.AddTreeMapped(config, "/etc/nakpanel", backup.IsDatabaseManagerLocalPath); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	reader, err := backup.NewArchiveReader(&buf, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	var kept bool
	for {
		h, err := reader.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		switch h.Name {
		case "files/etc/nakpanel/database-manager.key":
			t.Fatal("copied the source bridge key")
		case "files/etc/nakpanel/secret-keys.json":
			kept = true
		}
	}
	if !kept {
		t.Fatal("lost panel encryption keys")
	}
	if err = reader.Finish(); err != nil {
		t.Fatal(err)
	}
}

func TestServerBackupArchivesNativeSocketActivation(t *testing.T) {
	if !slices.Contains(serverBackupTrees, nativeRoot) || !slices.Contains(serverBackupExcluded, nativeFlag) {
		t.Fatal("native data and target-local opt-in inventory incorrect")
	}
	root := t.TempDir()
	socket := filepath.Join(root, "nakpanel-native-11-22-4.socket")
	service := filepath.Join(root, "nakpanel-native-11-22-4.service")
	link := filepath.Join(root, "sockets.target.wants", filepath.Base(socket))
	for _, file := range []string{socket, service} {
		if err := os.WriteFile(file, []byte("[Unit]"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Dir(link), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(socket, link); err != nil {
		t.Fatal(err)
	}
	units, err := collectNakpanelUnits(root)
	if err != nil || !slices.Equal(units, []string{socket, service, link}) {
		t.Fatalf("collected units %v, %v", units, err)
	}
}

func TestServerBackupTreesIncludeDNSSECAndChallengeConfiguration(t *testing.T) {
	for _, root := range []string{"/etc/bind/nakpanel", bindSigningRoot, "/etc/nakpanel"} {
		if !slices.Contains(serverBackupTrees, root) {
			t.Fatalf("backup loses %s", root)
		}
	}
	if backup.IsDatabaseManagerLocalPath("/etc/nakpanel/dns01") || slices.Contains(serverBackupExcluded, "/etc/nakpanel/dns01") {
		t.Fatal("DNS challenge state excluded")
	}
}
