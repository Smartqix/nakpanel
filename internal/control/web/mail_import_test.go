package web

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestMailImportRenderAndBrowserFixtures(t *testing.T) {
	for _, state := range []string{"preview", "copying", "attention_required", "complete"} {
		t.Run(state, func(t *testing.T) {
			item := types.MailImport{ID: "imp_fixture", MailboxID: 1, State: state, Discovered: 2, Copied: 1, Verified: 1}
			if state == "attention_required" {
				item.LastError = "The append acknowledgement was lost. Reconcile the receipt before retrying."
			}
			if state == "complete" {
				item.Copied = 2
				item.Verified = 2
			}
			imports := types.MailImportWorkspace{SiteID: 7, Domain: "owned.test", Mailboxes: []types.MailImportMailbox{{ID: 1, Address: "test@owned.test", Active: true}}, Imports: []types.MailImport{item}, Selected: &item, Folders: []types.MailImportFolder{{ID: 1, Source: "INBOX", Target: "INBOX", Messages: 2, Bytes: 1234, Approved: true}}}
			data := dashboard.Data{Sites: []dashboard.Site{{ID: 7, Domain: "owned.test", SubscriptionID: 20, Status: "active"}}, Subscriptions: []types.SubscriptionSummary{{ID: 20, PlanName: "Business", SubscriptionName: "Hosting", Status: "active"}}}
			var output bytes.Buffer
			err := RoutedDashboardPage("Mail imports", auth.SessionUser{ID: 1, Role: auth.RoleAdmin}, data, DashboardActions{}, WorkspaceView{Route: "site-detail", Tab: "mail-imports", DetailID: 7, CSRFToken: "test-token", MailImports: &imports}).Render(context.Background(), &output)
			if err != nil {
				t.Fatal(err)
			}
			for _, label := range []string{"Import mail", "Source IMAP hostname", "Destination mailbox password", AssetURL("mail-import.js"), "data-mail-import-count"} {
				if !strings.Contains(output.String(), label) {
					t.Fatalf("missing %s", label)
				}
			}
			if strings.Contains(output.String(), `value="source-secret"`) {
				t.Fatal("password rendered")
			}
			if strings.Contains(output.String(), "Before switching mail delivery") != (state == "complete") {
				t.Fatal("mail cutover guidance must follow completed verification")
			}
			if state == "complete" && !strings.Contains(output.String(), `class="np-mail-import-cutover"`) {
				t.Fatal("cutover checklist lacks its padded content wrapper")
			}
			if dir := os.Getenv("NAKPANEL_MAIL_UI_FIXTURES"); dir != "" {
				if err = os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(filepath.Join(dir, state+".html"), output.Bytes(), 0600); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestMailGateOffersActionsForCurrentScope(t *testing.T) {
	data, _ := domainDesignFixture()
	sub := data.Subscriptions[0]
	sub.PlanID = 9
	for _, tc := range []struct {
		role                  auth.Role
		support               int64
		status, want, exclude string
	}{
		{auth.RoleAdmin, 0, "active", "Edit the service plan", "Review subscription status"},
		{auth.RoleReseller, 0, "suspended", "Review subscription status", "Edit the service plan"},
		{auth.RoleAdmin, 88, "active", "Contact your hosting provider", "/service-plans/"},
		{auth.RoleClient, 0, "active", "Contact your hosting provider", "/service-plans/"},
	} {
		sub.Status = tc.status
		var out bytes.Buffer
		v := WorkspaceView{Route: "site-detail", Tab: "mail", DetailID: 1, SupportCustomerID: tc.support}
		if err := domainMail(auth.SessionUser{Role: tc.role}, data.Sites[0], sub, data, v).Render(context.Background(), &out); err != nil {
			t.Fatal(err)
		}
		body := out.String()
		if !strings.Contains(body, tc.want) || strings.Contains(body, tc.exclude) || strings.Contains(body, "Import mail") {
			t.Errorf("wrong mail recovery action for role %s, support %d, status %s", tc.role, tc.support, tc.status)
		}
		if strings.Contains(body, "Mail import history") != (tc.support == 0 && tc.role != auth.RoleClient) {
			t.Errorf("unexpected mail history for %s, support %d", tc.role, tc.support)
		}
	}
}
