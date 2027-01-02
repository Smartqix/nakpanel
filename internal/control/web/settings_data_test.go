package web

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/nakroteck/nakpanel/internal/types"
)

func renderDataSettings(t *testing.T, page templ.Component) string {
	t.Helper()
	var b bytes.Buffer
	if err := page.Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "@icon(") {
		t.Error("rendered a literal icon directive")
	}
	return b.String()
}

func TestMailSettingsDedicatedPageProtectsRelay(t *testing.T) {
	view := WorkspaceView{CSRFToken: "csrf", MailSettings: types.MailSettingsView{
		MailHostname: "mail.example.test", SmarthostHost: "relay.example.test", SmarthostPort: 587, SmarthostConfigured: true,
	}}
	body := renderDataSettings(t, mailServerSettings(view))
	for _, marker := range []string{
		"Mail server settings", "mail.example.test", "relay.example.test", `value="587"`, "data-np-dirty-guard",
		`name="current_password"`, `action="/settings/mail"`, `name="clear_smarthost"`,
		`action="/settings/mail/reconfigure"`, `formaction="/settings/mail/restart"`,
		`name="smarthost_password"`, "data-np-mail-status",
	} {
		if !strings.Contains(body, marker) {
			t.Errorf("missing mail control %q", marker)
		}
	}
	if strings.Contains(body, "<dialog") || strings.Contains(body, `name="smarthost_password" value=`) {
		t.Error("mail settings must be a page without prefilled credentials")
	}
	view.MailSettingsError = "Settings unavailable"
	body = renderDataSettings(t, mailServerSettings(view))
	if strings.Contains(body, "<form") || !strings.Contains(body, view.MailSettingsError) {
		t.Error("loading failure should hide mail actions and show the error")
	}
}

func TestDatabaseSettingsKeepProtectedEditsInNamedDialogs(t *testing.T) {
	body := renderDataSettings(t, databaseAdministration(WorkspaceView{CSRFToken: "csrf"}))
	for _, marker := range []string{
		`popover="auto"`, `id="db-edit-role"`, `id="db-edit-password"`, `aria-describedby="db-target-role"`, `aria-describedby="db-target-password"`,
		"Choose a role", `value="schema-manager"`, `autocomplete="new-password"`,
		"data-np-database-refresh", "Check tables", "data-np-check-result",
	} {
		if !strings.Contains(body, marker) {
			t.Errorf("missing database control %q", marker)
		}
	}
	for _, marker := range []string{"data-np-reauth-form", "data-np-operation-error", "data-np-dialog-close autofocus"} {
		if strings.Count(body, marker) != 2 {
			t.Errorf("both dialogs require %q", marker)
		}
	}
	if strings.Contains(body, `value="read-only" selected`) {
		t.Error("a role must be chosen explicitly")
	}
}
