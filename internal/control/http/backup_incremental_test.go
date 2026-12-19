package panelhttp

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/provision"
)

type incrementalManagerFixture struct {
	fakePhase6Manager
	changes []provision.IncrementalChange
}

func (f *incrementalManagerFixture) IncrementalSchedules(context.Context, auth.SessionUser) ([]provision.IncrementalSchedule, error) {
	return nil, nil
}
func (f *incrementalManagerFixture) ChangeIncremental(_ context.Context, actor auth.SessionUser, change provision.IncrementalChange) error {
	f.changes = append(f.changes, change)
	if change.Revision != 1 {
		return provision.ErrIncrementalConflict
	}
	return nil
}
func TestIncrementalAdminOnly(t *testing.T) {
	const endpoint = "/tools-settings/backups/incremental"
	const good = `{"site_id":42,"revision":1,"action":"enable","frequency_hours":6}`
	for _, role := range []auth.Role{auth.RoleClient, auth.RoleReseller, auth.RoleAdmin} {
		f := &incrementalManagerFixture{}
		h, _ := newTestHandlerWithOptions(t, role, ServerOptions{Phase6Manager: f})
		email, password := "admin@nakpanel.test", "NakpanelAdmin!2026"
		if role == auth.RoleClient {
			email, password = "client@nakpanel.test", "NakpanelClient!2026"
		}
		if role == auth.RoleReseller {
			email, password = "reseller@nakpanel.test", "NakpanelReseller!2026"
		}
		cookie := login(t, h, email, password)
		post := func(path, body string, csrf bool) int {
			r := httptest.NewRequest("POST", "https://panel.test"+path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			if csrf {
				addAuthenticatedCookie(r, cookie)
			} else {
				r.AddCookie(cookie)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w.Code
		}
		if post("/support/customers/4"+endpoint, good, true) < 400 || post(endpoint, good, false) < 400 || post(endpoint+"?support_customer_id=4", good, true) < 400 || post(endpoint, `{"repository_id":"injected"}`, true) < 400 || post(endpoint, good+"{}", true) < 400 || len(f.changes) > 0 {
			t.Fatal("unsafe schedule change")
		}
		code := post(endpoint, good, true)
		if role != auth.RoleAdmin {
			if code < 400 || len(f.changes) > 0 {
				t.Fatal("allowed non-admin", role, code)
			}
			continue
		}
		if code != 200 || len(f.changes) != 1 || f.changes[0].SiteID != 42 {
			t.Fatal(code, f.changes)
		}
		if code = post(endpoint, `{"site_id":42,"revision":2,"action":"pause"}`, true); code != 409 {
			t.Fatal(code)
		}
	}
}
