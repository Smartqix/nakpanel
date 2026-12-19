package panelhttp

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestMigrationMetadataUpload(t *testing.T) {
	xml, err := os.ReadFile("../../../tools/migration/testdata/plesk.xml")
	if err != nil {
		t.Fatal(err)
	}
	js, err := os.ReadFile("../../../tools/migration/testdata/cpanel.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range []auth.Role{auth.RoleAdmin, auth.RoleReseller, auth.RoleClient} {
		d := dashboard.Data{Capabilities: types.RuntimeCapabilities{PHPRuntimes: []types.PHPRuntimeCapability{{Version: "8.4", Ready: true}}}}
		h, _ := newTestHandlerWithOptions(t, role, ServerOptions{DashboardReader: &fakeDashboardReader{data: d}})
		cookie := login(t, h, string(role)+"@nakpanel.test", "Nakpanel"+strings.ToUpper(string(role[:1]))+string(role[1:])+"!2026")
		submit := func(source, inventory string, file []byte, csrf bool) *httptest.ResponseRecorder {
			t.Helper()
			var body bytes.Buffer
			writer := multipart.NewWriter(&body)
			req := httptest.NewRequest("POST", "https://panel.test/tools-settings/migration", &body)
			req.AddCookie(cookie)
			req.Header.Set("Content-Type", writer.FormDataContentType())
			if csrf {
				_ = writer.WriteField("csrf_token", csrfToken(req))
			}
			_ = writer.WriteField("source", source)
			_ = writer.WriteField("inventory", inventory)
			if file != nil {
				part, err := writer.CreateFormFile("metadata", "PRIVATE")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := part.Write(file); err != nil {
					t.Fatal(err)
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			req.ContentLength = int64(body.Len())
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if strings.Contains(w.Body.String(), "PRIVATE") {
				t.Fatal("source content or filename leaked")
			}
			return w
		}
		if role != auth.RoleAdmin {
			if got := submit("Plesk", "", xml, true); got.Code != http.StatusForbidden {
				t.Fatalf("role %s read inventory: %d", role, got.Code)
			}
			continue
		}
		for _, tc := range []struct {
			source      string
			file        []byte
			draft, held string
		}{
			{"Plesk", xml, "shop.example.test,8.4,review,review", "faq.example.test"},
			{"cPanel", bytes.Replace(js, []byte(`"reason":"OK"`), []byte(`"reason":"PRIVATE"`), 1), "blog.example.test,8.5,review,review", "disabled.example.test"},
		} {
			rec := submit(tc.source, "", tc.file, true)
			html := rec.Body.String()
			if rec.Code != 200 || !strings.Contains(html, tc.draft) || !strings.Contains(html, tc.held) || strings.Contains(html, tc.held+",") || strings.Contains(html, "migration_domain=") || !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
				t.Fatalf("unexpected preview for %s: HTTP %d, draft=%v hold=%v", tc.source, rec.Code, strings.Contains(html, tc.draft), strings.Contains(html, tc.held))
			}
		}
		if w := submit("Plesk", "shop.example.test,8.4,mariadb,imap", nil, true); w.Code != 200 || !strings.Contains(w.Body.String(), "migration_domain=shop.example.test") {
			t.Fatalf("missing reviewed action: %d", w.Code)
		}
		if w := submit("Plesk", "", xml, false); w.Code != 403 {
			t.Fatalf("missing CSRF=%d", w.Code)
		}
		if w := submit("Plesk", "", make([]byte, migrationFormLimit+1), true); w.Code != 413 {
			t.Fatalf("body limit=%d", w.Code)
		}
		for _, bad := range []struct {
			data []byte
			csv  string
		}{
			{xml, "example.test,static,none,none"}, {js, ""}, {[]byte(`<!DOCTYPE PRIVATE><packet/>`), ""}, {[]byte("PRIVATE"), ""}, {make([]byte, (4<<20)+1), ""},
		} {
			w := submit("Plesk", bad.csv, bad.data, true)
			if w.Code != 200 || !strings.Contains(w.Body.String(), `role="alert"`) || strings.Contains(w.Body.String(), "migration_domain=") {
				t.Fatalf("unsafe file accepted: %d", w.Code)
			}
		}
	}
}
