package web

import (
	"bytes"
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestAddonFormStartsFromWhatIsAttached(t *testing.T) {
	plans := []types.AddonPlan{
		{ID: 1, Name: "Extra backups", IsActive: true},
		{ID: 2, Name: "More disk", IsActive: true},
		{ID: 3, Name: "Old bundle", IsActive: false},
		{ID: 4, Name: "Never attached", IsActive: false},
		{ID: 5, Name: "Another reseller's", IsActive: true, ResellerID: 9},
	}
	subscription := types.SubscriptionSummary{ID: 20, AddonIDs: []int64{1, 3, 77}}
	var out bytes.Buffer
	if err := subscriptionAddons(subscription, dashboard.Data{AddonPlans: plans}, WorkspaceView{CSRFToken: "csrf"}).Render(context.Background(), &out); err != nil {
		t.Fatal(err)
	}
	html := out.String()
	ticked := func(id string) bool {
		box := regexp.MustCompile(`<input type="checkbox" name="addon_id" value="` + id + `"[^>]*>`).FindString(html)
		return strings.Contains(box, " checked")
	}
	if !ticked("1") || !ticked("3") || ticked("2") {
		t.Fatalf("ticks do not match what is attached:\n%s", html)
	}
	if !strings.Contains(html, `<input type="hidden" name="addon_id" value="77">`) {
		t.Error("an attached add-on this person cannot see would be removed without a word")
	}
	if strings.Contains(html, "Never attached") || strings.Contains(html, "Another reseller") {
		t.Error("the form offers add-ons that cannot be attached")
	}
	if !strings.Contains(html, "Retired. If you remove it") {
		t.Error("a retired add-on needs a warning before removal")
	}
}

func TestAddonResourceSummary(t *testing.T) {
	for _, tc := range []struct {
		limits types.SubscriptionEntitlements
		want   string
	}{
		{types.SubscriptionEntitlements{MaxBackups: 16}, "+16 backup slots"},
		{types.SubscriptionEntitlements{MaxSites: 1, MaxDatabases: 2, MaxMailboxes: -1}, "+1 domain · +2 databases · unlimited mailboxes"},
		{types.SubscriptionEntitlements{BackupStorageMB: 100}, "+100 MB backup storage"},
		{types.SubscriptionEntitlements{AllowSSH: true, BackupRetentionDays: 14}, "See add-on details"},
	} {
		if got := addonResourceSummary(tc.limits); got != tc.want {
			t.Errorf("addonResourceSummary() = %q, want %q", got, tc.want)
		}
	}
}
