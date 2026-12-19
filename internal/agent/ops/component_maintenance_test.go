package ops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/types"
)

func TestManagedSecuritySelectionIncludesEveryApprovedPackage(t *testing.T) {
	const available = "Inst openssl [3.0.1] (3.0.2 Ubuntu:26.04/resolute-security [arm64])\n" +
		"Inst curl [9.0] (9.1 Ubuntu:26.04/resolute-updates, Ubuntu:26.04/resolute-security [arm64])\n" +
		"Inst security-tool [1.2] (1.3 Ubuntu:26.04/resolute-updates [arm64])\n"
	items := parseAPTUpgradeSimulation([]byte(available))
	if len(items) != 3 || !items[0].Security || !items[1].Security || items[2].Security {
		t.Fatalf("security classification = %+v", items)
	}
	runner := &managedOpsRunner{output: map[string][]byte{"apt-get -s -o APT::Get::Show-Upgraded=true upgrade": []byte(available)}}
	manager := NewManagedOperations(ManagedOperationsOptions{Runner: runner})
	_, err := manager.ApplyUpdates(context.Background(), types.ApplyUpdatesReq{SecurityOnly: true, DryRun: true, OperationID: "op-approved-pair", Packages: items[:2]})
	if err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 2 || strings.Join(runner.calls[1].args, " ") != "-s --no-remove install --only-upgrade curl openssl" {
		t.Fatalf("expected simulation of both approved packages: %+v", runner.calls)
	}
}

func TestPackageIndexTimeIgnoresLocksAndDirectories(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "partial"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "lock"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if !latestAPTListModTime(dir).IsZero() {
		t.Fatal("lock and cache directories cannot establish a current index")
	}
	path := filepath.Join(dir, "ubuntu_resolute-security_InRelease")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	modified := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}
	if !latestAPTListModTime(dir).Equal(modified) {
		t.Fatal("signed release date was masked by unrelated files")
	}
}
