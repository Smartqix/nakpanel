package panelhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

type secretNavigationServices struct{ fakeMailDomainServices }

func (*secretNavigationServices) UpsertFTPAccount(context.Context, auth.SessionUser, int64, types.FTPAccountInput) (int64, string, error) {
	return 1, "secret<&password", nil
}
func (*secretNavigationServices) ConfigureValkey(context.Context, auth.SessionUser, int64, types.ValkeyInput) (string, error) {
	return "secret<&password", nil
}
func (*secretNavigationServices) UpsertProtectedDirectory(context.Context, auth.SessionUser, int64, types.ProtectedDirectoryInput) (int64, string, error) {
	return 1, "secret<&password", nil
}
func (*secretNavigationServices) QueueGitDeployment(context.Context, auth.SessionUser, int64, int64) (int64, error) {
	return 1, nil
}
func (*secretNavigationServices) RotateGitWebhook(context.Context, auth.SessionUser, int64, int64) (string, error) {
	return "secret<&password", nil
}
func (*secretNavigationServices) TriggerGitWebhook(context.Context, int64, string) error { return nil }

func TestSecretPOSTRepresentations(t *testing.T) {
	data := dashboard.Data{Sites: []dashboard.Site{{ID: 7, SubscriptionID: 20, Domain: "owned.test"}}, Subscriptions: []types.SubscriptionSummary{{ID: 20}}}
	service := &secretNavigationServices{}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DomainManager: service, DashboardReader: &fakeDashboardReader{data: data}})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	for _, tc := range []struct {
		path, title string
		status      int
	}{
		{"/subscriptions/20/ftp", "FTPS account created", 201},
		{"/subscriptions/20/valkey", "Cache credential rotated", 200},
		{"/sites/7/git/webhook", "Webhook credential rotated", 201},
		{"/subscriptions/20/protected-directories", "Protected directory saved", 201},
	} {
		for _, representation := range []struct {
			fragment bool
			accept   string
		}{{false, "text/html"}, {true, "text/html"}, {true, "application/json"}} {
			fragment := representation.fragment
			t.Run(tc.path+map[bool]string{false: "/full/", true: "/fragment/"}[fragment]+representation.accept, func(t *testing.T) {
				req := httptest.NewRequest(http.MethodPost, "https://panel.test"+tc.path, strings.NewReader("site_id=7&username=test&path=private&password=test"))
				req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				req.Header.Set("Accept", representation.accept)
				if fragment {
					req.Header.Set("X-Nakpanel-Fragment", "main")
				}
				addAuthenticatedCookie(req, cookie)
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				body := rec.Body.String()
				if rec.Code != tc.status || rec.Header().Get("Cache-Control") != "no-store" {
					t.Fatalf("response: %d %v %s", rec.Code, rec.Header(), body)
				}
				for _, marker := range []string{tc.title, "shown once", "secret&lt;&amp;password", ">Continue</a>"} {
					if !strings.Contains(body, marker) {
						t.Errorf("missing %s: %s", marker, body)
					}
				}
				if fragment {
					for _, marker := range []string{`data-keep-shell="true"`, `data-np-fragment="main"`, `data-np-copy-secret`} {
						if !strings.Contains(body, marker) {
							t.Errorf("missing %s: %s", marker, body)
						}
					}
					if strings.Contains(body, "<!doctype") || strings.Contains(body, `data-np-shell="sidebar"`) {
						t.Fatal("fragment replaced shell")
					}
				} else {
					if !strings.Contains(body, "data-np-copy-secret") || !strings.Contains(body, "np-routed-layout") || rec.Header().Get("X-Robots-Tag") != "noindex" {
						t.Fatal("credential must use the authenticated shell and stay private")
					}
				}
			})
		}
	}
}

func TestValkeyFormKeepsZeroAndSeparatesFlush(t *testing.T) {
	for _, tc := range []struct {
		form         string
		valid, flush bool
	}{
		{"idle_timeout_seconds=0", true, false},
		{"idle_timeout_seconds=invalid", false, false},
		{"cpu_percent=-1", false, false},
		{"max_clients=0", false, false},
		{"process_limit=4097", false, false},
		{"flush=true&confirm=flush&desired_state=enabled&memory_mb=24", true, true},
		{"flush=true&confirm=flush&rotate_credential=true", false, false},
		{"flush=true", false, false},
	} {
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if err := req.ParseForm(); err != nil {
			t.Fatal(err)
		}
		got, err := valkeyForm(req)
		if (err == nil) != tc.valid || (tc.valid && got.IdleTimeoutSeconds != 0) || (tc.flush && got != (types.ValkeyInput{Flush: true})) {
			t.Errorf("%s: got %+v, %v", tc.form, got, err)
		}
	}
}

func TestCredentialSupportReturnLinks(t *testing.T) {
	data := dashboard.Data{
		Customers:     []types.Customer{{ID: 88, DisplayName: "Checked Customer"}},
		Subscriptions: []types.SubscriptionSummary{{ID: 20, CustomerID: 88}},
	}
	handler, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{DomainManager: &secretNavigationServices{}, DashboardReader: &fakeDashboardReader{data: data}})
	cookie := login(t, handler, "admin@nakpanel.test", "NakpanelAdmin!2026")
	for _, tc := range []struct{ service, form, target string }{
		{"ftp", "resource_id=4", "subscriptions/20?tab=access"},
		{"protected-directories", "site_id=7", "subscriptions/20?tab=access"},
		{"valkey", "rotate_credential=true", "subscriptions/20?tab=cache"},
		{"ftp", "return_to=site-access&site_id=7", "sites/7/access"},
		{"valkey", "return_to=site-redis&site_id=7", "sites/7/redis"},
	} {
		req := httptest.NewRequest(http.MethodPost, "https://panel.test/subscriptions/20/"+tc.service, strings.NewReader("support_customer_id=88&"+tc.form))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		addAuthenticatedCookie(req, cookie)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		body := rec.Body.String()
		if !strings.Contains(body, `href="/support/customers/88/`+tc.target+`">Continue`) || !strings.Contains(body, "Checked Customer") || strings.Contains(body, `id="customer-dialog"`) {
			t.Errorf("wrong support scope for %s (HTTP %d)", tc.target, rec.Code)
		}
	}
}
