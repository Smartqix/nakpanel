package panelhttp

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/integrations"
)

func TestExtensionCatalogAccess(t *testing.T) {
	for _, role := range []auth.Role{auth.RoleAdmin, auth.RoleClient, auth.RoleReseller} {
		h, _ := newTestHandlerWithOptions(t, role, ServerOptions{})
		cookie := login(t, h, string(role)+"@nakpanel.test", "Nakpanel"+strings.ToUpper(string(role[:1]))+string(role[1:])+"!2026")
		base := "/tools-settings/extensions"
		for _, url := range []string{base, base + "/whmcs.zip", base + "/monitor.zip", base + "/openapi.json", base + "/unknown.zip"} {
			r := httptest.NewRequest("GET", "https://panel.test"+url, nil)
			addAuthenticatedCookie(r, cookie)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			want := 200
			if strings.HasSuffix(url, "unknown.zip") {
				want = 404
			}
			if role != auth.RoleAdmin {
				want = 403
			}
			if w.Code != want {
				t.Fatalf("%s %s %d", role, url, w.Code)
			}
			if want != 200 {
				continue
			}
			switch url {
			case base:
				for _, p := range integrations.Catalog() {
					if !strings.Contains(w.Body.String(), p.Digest) {
						t.Error("missing checksum")
					}
				}
			case base + "/openapi.json":
				var spec struct{ Paths map[string]any }
				if json.Unmarshal(w.Body.Bytes(), &spec) != nil || len(spec.Paths) != 10 || spec.Paths["/accounts/{ref}/usage"] == nil {
					t.Fatal("incomplete specification")
				}
			default:
				z, e := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
				if e != nil || len(z.File) != 2 {
					t.Fatalf("archive %v", e)
				}
				for _, p := range integrations.Catalog() {
					if p.URL() == url && fmt.Sprintf("%x", sha256.Sum256(w.Body.Bytes())) != p.Digest {
						t.Fatal("checksum")
					}
				}
			}
		}
	}
}
