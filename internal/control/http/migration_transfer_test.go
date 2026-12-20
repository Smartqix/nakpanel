package panelhttp

import (
	"bytes"
	"context"
	"github.com/nakroteck/nakpanel/internal/control/auth"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"
)

type transferTestFiles struct {
	FileManagerService
	called int
}

func (f *transferTestFiles) UploadMaxBytes() int64 { return 32 << 20 }
func (f *transferTestFiles) StageMigration(_ context.Context, user auth.SessionUser, id int64, domain, digest string, file io.Reader) error {
	b, _ := io.ReadAll(file)
	if user.Role == auth.RoleAdmin && id == 3 && domain == "example.test" && digest == strings.Repeat("a", 64) && string(b) == "private bytes" {
		f.called++
	}
	return nil
}
func TestMigrationTransferAccess(t *testing.T) {
	for _, role := range []auth.Role{auth.RoleAdmin, auth.RoleReseller, auth.RoleClient} {
		files := &transferTestFiles{}
		h, _ := newTestHandlerWithOptions(t, role, ServerOptions{FileManager: files})
		cookie := login(t, h, string(role)+"@nakpanel.test", "Nakpanel"+strings.ToUpper(string(role[:1]))+string(role[1:])+"!2026")
		for _, valid := range []bool{false, true} {
			body := new(bytes.Buffer)
			form := multipart.NewWriter(body)
			r := httptest.NewRequest("POST", "https://panel.test/tools-settings/migration/transfer", body)
			r.AddCookie(cookie)
			r.Header.Set("Content-Type", form.FormDataContentType())
			if valid {
				_ = form.WriteField("csrf_token", csrfToken(r))
			}
			_ = form.WriteField("site_id", "3")
			_ = form.WriteField("domain", "Example.TEST")
			_ = form.WriteField("sha256", strings.Repeat("A", 64))
			file, err := form.CreateFormFile("archive", "private.zip")
			if err != nil {
				t.Fatal(err)
			}
			_, _ = file.Write([]byte("private bytes"))
			if err := form.Close(); err != nil {
				t.Fatal(err)
			}
			r.ContentLength = int64(body.Len())
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if role == auth.RoleAdmin && valid {
				if w.Code != 303 || files.called != 1 || !strings.HasSuffix(w.Header().Get("Location"), "notice=migration-staged") {
					t.Fatalf("%d %v %s", w.Code, files.called, w.Body.String())
				}
			} else if w.Code != 403 || files.called != 0 {
				t.Fatalf("%v %v %v", role, w.Code, files.called)
			}
			if strings.Contains(w.Body.String(), "private") {
				t.Fatal("upload leaked into response")
			}
		}
	}
}
