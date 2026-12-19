package panelhttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/provisioningapi"
	"github.com/nakroteck/nakpanel/internal/control/workspace"
	"github.com/nakroteck/nakpanel/internal/testutil/removaldb"
)

type monitorReader struct {
	fakeWorkspaceService
	seen auth.SessionUser
	id   int64
}

func (m *monitorReader) ReadSiteStatus(_ context.Context, a auth.SessionUser, id int64) (workspace.SiteStatus, error) {
	m.seen, m.id = a, id
	switch id {
	case 111:
		return workspace.SiteStatus{SiteID: id, Domain: "test.invalid", State: "active"}, nil
	case 112:
		return workspace.SiteStatus{SiteID: 111, Domain: "private.invalid"}, nil
	case 113:
		return workspace.SiteStatus{}, errors.New("private.invalid")
	}
	return workspace.SiteStatus{}, workspace.ErrNotFound
}

func TestSiteStatusSessionContract(t *testing.T) {
	reader := &monitorReader{}
	ui, session := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{Workspace: reader})
	handler := provisioningapi.NewRootHandler(provisioningapi.RootOptions{UI: ui, API: http.NotFoundHandler()})
	session.tokenHash = auth.TokenHash("session")
	session.expiresAt = time.Date(2026, 7, 8, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		method, id, credential string
		status                 int
		called                 bool
	}{
		{"GET", "111", "", 401, false}, {"GET", "111", "invalid", 401, false}, {"GET", "111", "bearer", 401, false},
		{"GET", "111", "mixed", 401, false}, {"GET", "-1", "session", 404, false}, {"GET", "1a", "session", 404, false},
		{"GET", "111", "session", 200, true}, {"GET", "112", "session", 404, true}, {"GET", "113", "session", 503, true},
		{"GET", "114", "session", 404, true}, {"GET", "111", "query", 400, false},
		{"POST", "111", "session", 405, false}, {"PUT", "111", "session", 405, false}, {"DELETE", "111", "session", 405, false},
	} {
		t.Run(tc.method+tc.id+tc.credential, func(t *testing.T) {
			reader.id = 0
			r := httptest.NewRequest(tc.method, "https://panel.test/api/workspace/sites/"+tc.id+"/status", nil)
			if tc.credential == "query" {
				r.URL.RawQuery = "customer_id=7"
			}
			if tc.credential == "bearer" || tc.credential == "mixed" {
				r.Header.Set("Authorization", "Bearer billing")
			}
			if tc.credential != "" && tc.credential != "bearer" {
				cookie := &http.Cookie{Name: SessionCookieName, Value: "session"}
				if tc.credential == "invalid" {
					cookie.Value = "invalid"
				}
				addAuthenticatedCookie(r, cookie)
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			if w.Code != tc.status || (reader.id != 0) != tc.called || strings.Contains(w.Body.String(), "private.invalid") {
				t.Fatalf("status=%d called=%d body=%q", w.Code, reader.id, w.Body.String())
			}
			if tc.called && (reader.seen.ID != 1 || reader.seen.Role != auth.RoleClient) {
				t.Fatal("lost user scope")
			}
			if tc.method == "GET" && (!strings.Contains(w.Header().Get("Cache-Control"), "no-store") || !json.Valid(w.Body.Bytes())) {
				t.Fatal("expected no-store JSON")
			}
		})
	}
}

func TestSiteStatusSessionPostgres(t *testing.T) {
	db := removaldb.New(t, "")
	own := removaldb.Site(t, db, 2, "owned.test", nil)
	foreign := removaldb.Site(t, db, 1, "unrelated.test", nil)
	h, s := newTestHandlerWithOptions(t, auth.RoleClient, ServerOptions{Workspace: workspace.NewStore(db)})
	s.tokenHash = auth.TokenHash("test")
	s.expiresAt = time.Date(2026, 7, 8, 0, 0, 0, 0, time.UTC)
	s.user.ID = 2
	check := func(id int64, want int) {
		t.Helper()
		req := httptest.NewRequest("GET", fmt.Sprintf("https://panel.test/api/workspace/sites/%d/status", id), nil)
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "test"})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != want || strings.Contains(rec.Body.String(), "unrelated.test") {
			t.Fatalf("site %d status=%d response=%q", id, rec.Code, rec.Body.String())
		}
	}
	check(own, 200)
	check(foreign, 404)
	if _, err := db.Exec("UPDATE users SET login_disabled=true WHERE id=2"); err != nil {
		t.Fatal(err)
	}
	check(own, 404)
}
