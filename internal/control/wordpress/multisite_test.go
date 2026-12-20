package wordpress

import (
	"github.com/nakroteck/nakpanel/internal/types"
	"testing"
)

func TestWordPressNetworkPermissionAndCoverage(t *testing.T) {
	l := testMaintenance()
	l.policy.Permissions.WordPressMultisite = true
	l.instance.Inventory.Multisite = true
	l.instance.Inventory.Sites = []types.WordPressSubsite{{ID: 1, Path: "/"}, {ID: 2, Path: "/news/"}}
	l.operation.Kind = types.WordPressActionArchiveSubsite
	l.operation.TargetType = types.WordPressTargetSubsite
	l.operation.TargetSlug = "2.news"
	l.operation.RequestedVersion = ""
	if err := l.validate(); err != nil {
		t.Fatal(err)
	}
	if !l.operation.Kind.NeedsRecoveryPoint() || operationRequest(l).NetworkDatabase != l.databaseName {
		t.Fatal("missing backup or database binding")
	}
	if _, ok := maintenanceCandidate(l.instance.Inventory, 1); ok || maintenanceReady(l.instance) {
		t.Fatal("network eligible for automatic single-site updates")
	}
	for _, edit := range []func(*loadedOperation){
		func(o *loadedOperation) { o.policy.Permissions.WordPressMultisite = false },
		func(o *loadedOperation) { o.instance.DatabaseManaged = false },
		func(o *loadedOperation) { o.backupDatabases = nil },
		func(o *loadedOperation) { o.operation.TargetSlug = "2.old" },
		func(o *loadedOperation) { o.operation.Kind = types.WordPressActionUnarchiveSubsite },
		func(o *loadedOperation) { o.operation.Status = "running" },
		func(o *loadedOperation) { o.instance.MaintenanceMode = true },
	} {
		candidate := l
		edit(&candidate)
		if candidate.validate() == nil {
			t.Fatal("unsafe network action")
		}
	}
	for _, slug := range []string{"1.root", "2", "2.old/path", "02.news", "2..", "2.foo;", "2.bad_", "2.--foo", "999999999999999999999.news"} {
		if _, err := normalizeOperation(OperationInput{Action: l.operation.Kind, TargetType: l.operation.TargetType, TargetSlug: slug}); err == nil {
			t.Fatalf("accepted %s", slug)
		}
	}
}
