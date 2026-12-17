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
