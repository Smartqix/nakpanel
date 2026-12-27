package web

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
)

func TestBackupInventoryRecoveryAvailability(t *testing.T) {
	for _, tc := range []struct {
		name, archive, status string
		siteID                int64
		download, restore     bool
	}{
		{"attached", "fixture", "Ready", 1, true, true},
		{"retained without replacement", "fixture", "Retained", 0, true, false},
		{"missing archive", "", "Unavailable", 1, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := dashboard.Phase6Data{Backups: []dashboard.Backup{{
				ID: 9, SiteID: tc.siteID, TargetName: "example.test", Status: "active", ArchivePath: tc.archive,
			}}}
			var out bytes.Buffer
			view := WorkspaceView{SupportCustomerID: 88, CSRFToken: "fixture"}
			if err := routedBackups(data, nil, nil, DashboardActions{}, view).Render(context.Background(), &out); err != nil {
				t.Fatal(err)
			}
			html := out.String()
			if !strings.Contains(html, tc.status) || strings.Contains(html, `action="/backups"`) {
				t.Errorf("expected %s without backup creation", tc.status)
			}
			if strings.Contains(html, `href="/support/customers/88/backups/9/download"`) != tc.download ||
				strings.Contains(html, `action="/restores"`) != tc.restore {
				t.Error("unexpected recovery actions")
			}
			if tc.restore && (!strings.Contains(html, `name="support_customer_id" value="88"`) || !strings.Contains(html, "All website files of example.test") || !strings.Contains(html, `name="backup_first" value="true" checked`)) {
				t.Error("restore must preserve support scope, name what it replaces and offer a safety backup")
			}
		})
	}
}

func TestSubscriptionBackupManagerHasFocusedActionsAndNoCrampedRail(t *testing.T) {
	html := renderSubscriptionDetail(t, auth.RoleAdmin, "backups")
	for _, marker := range []string{"data-np-backup-manager", "Back Up Now", "Remove selected", "Search backups", "Filter backup domain", "6 backups", "Plan retention", "Check server settings before relying on automatic cleanup."} {
		if !strings.Contains(html, marker) {
			t.Errorf("missing backup workflow %q", marker)
		}
	}
	if strings.Contains(html, `class="np-detail-rail"`) || strings.Contains(html, "<span>Add website</span>") {
		t.Error("backup task is crowded by unrelated sidebar or primary action")
	}
}

func TestBackupManagerStatusTones(t *testing.T) {
	for status, want := range map[string]string{"active": "ok", "deleting": "run", "delete_failed": "fail", "pending": "pend"} {
		if got := statusPillClass(backupStatusLabel(status)); got != want {
			t.Errorf("%s: %s != %s", status, got, want)
		}
	}
}

func TestEmptyBackupManagerHasOneCreateAction(t *testing.T) {
	html := renderSubscriptionDetail(t, auth.RoleAdmin, "backups")
	if got := strings.Count(html, `data-np-dialog-open="np-backup-create-dialog"`); got != 1 {
		t.Fatalf("got %d create actions", got)
	}
	if strings.Contains(html, "Existing backups are never replaced automatically") {
		t.Fatal("the create dialog contradicts scheduled rotation")
	}
}
