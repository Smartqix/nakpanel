package panelhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/types"
)

type fakeNative struct {
	calls   int
	command types.NativeCommand
}

func (f *fakeNative) Run(_ context.Context, _ auth.SessionUser, _ int64, c types.NativeCommand) (types.NativeStatus, error) {
	f.calls++
	f.command = c
	return types.NativeStatus{ReleaseID: 77, Runtime: "node"}, nil
}
func TestNativeApplicationRequiresAdministratorAndBoundedSource(t *testing.T) {
	const marker = "test-source-not-for-logs"
	for _, tc := range []struct {
		name  string
		role  auth.Role
		extra string
		want  int
	}{
		{"valid", auth.RoleAdmin, "", 303},
		{"client", auth.RoleClient, "", 404},
		{"reseller", auth.RoleReseller, "", 404},
		{"support", auth.RoleAdmin, "support_customer_id", 404},
		{"UID", auth.RoleAdmin, "uid", 400},
		{"duplicate", auth.RoleAdmin, "runtime", 400},
		{"oversize", auth.RoleAdmin, "oversize", 400},
		{"csrf", auth.RoleAdmin, "csrf", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeNative{}
			ws := &fakeWorkspaceService{}
			handler, _ := newTestHandlerWithOptions(t, tc.role, ServerOptions{NativeApps: service, Workspace: ws})
			name, password := "admin", "NakpanelAdmin!2026"
			if tc.role == auth.RoleClient {
				name, password = "client", "NakpanelClient!2026"
			}
			if tc.role == auth.RoleReseller {
				name, password = "reseller", "NakpanelReseller!2026"
			}
			cookie := login(t, handler, name+"@nakpanel.test", password)
			form := url.Values{"revision": {"0"}, "runtime": {"node"}, "source": {marker}, "action": {"deploy"}}
			switch tc.extra {
			case "oversize":
				form.Set("source", marker+strings.Repeat("x", types.MaxNativeSource))
			case "", "csrf":
			default:
				form.Add(tc.extra, "9")
			}
			req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites/7/native-app", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			if tc.extra != "csrf" {
				addAuthenticatedCookie(req, cookie)
			} else {
				req.AddCookie(cookie)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want || (service.calls == 1) != (tc.want == 303) || strings.Contains(rec.Body.String(), marker) {
				t.Fatalf("status=%d, calls=%d", rec.Code, service.calls)
			}
			for _, audit := range ws.audits {
				if strings.Contains(string(audit.Metadata), marker) {
					t.Fatal("application source in audit")
				}
			}
		})
	}
}
