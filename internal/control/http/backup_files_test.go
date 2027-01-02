package panelhttp

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	controlfiles "github.com/nakroteck/nakpanel/internal/control/filemanager"
	"github.com/nakroteck/nakpanel/internal/control/provision"
	"github.com/nakroteck/nakpanel/internal/control/web"
	"github.com/nakroteck/nakpanel/internal/types"
)

type backupFileFixture struct {
	fakePhase6Manager
	b        provision.BackupFileSource
	raw      []byte
	restores int
	conflict bool
}

func (f *backupFileFixture) BackupFileSourceFor(_ context.Context, _ auth.SessionUser, id int64) (provision.BackupFileSource, error) {
	if id != f.b.ID {
		return provision.BackupFileSource{}, provision.ErrForbidden
	}
	return f.b, nil
}
func (f *backupFileFixture) ReadBackupFor(_ context.Context, _ auth.SessionUser, id, offset int64, _ int) (types.ReadBackupChunkResult, error) {
	return types.ReadBackupChunkResult{BackupID: id, Offset: offset, Size: f.b.Size, SHA256: f.b.SHA256, Data: f.raw[offset:min(offset+31, f.b.Size)]}, nil
}
func (f *backupFileFixture) RestoreMissingBackupFileFor(_ context.Context, _ auth.SessionUser, b provision.BackupFileSource, name, token string, n int64) error {
	if b != f.b || name != "img/photo.bin" || n != 3 || token == "" {
		return provision.ErrForbidden
	}
	if f.conflict {
		return provision.ErrBackupBusy
	}
	f.restores++
	return nil
}
func newBackupArchiveFixture(t *testing.T, extra ...string) *backupFileFixture {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, name := range append([]string{"manifest.json", "files/img/photo.bin", "databases/private.sql"}, extra...) {
		data := []byte{0, 99, 255}
		if name == "manifest.json" {
			data = []byte(`{"domain":"owned.test"}`)
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Size: int64(len(data)), Mode: 0640}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range []error{tw.Close(), gz.Close()} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return &backupFileFixture{raw: buf.Bytes(), b: provision.BackupFileSource{ID: 7, Domain: "owned.test", SubscriptionID: 3, CustomerID: 88, SiteID: 4, Size: int64(buf.Len()), SHA256: fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))}}
}
func TestBackupFilesBrowseDownloadRestore(t *testing.T) {
	f := newBackupArchiveFixture(t)
	files := &fakeFileManagerService{site: controlfiles.Site{ID: 4, SubscriptionID: 3, CustomerID: 88, Domain: "owned.test", Status: "active"}}
	h, _ := newTestHandlerWithOptions(t, auth.RoleAdmin, ServerOptions{FileManager: files, Phase6Manager: f, Workspace: &fakeWorkspaceService{}, DashboardReader: &fakeDashboardReader{data: dashboard.Data{Subscriptions: []types.SubscriptionSummary{{ID: 3, CustomerID: 88}}}}})
	cookie := login(t, h, "admin@nakpanel.test", "NakpanelAdmin!2026")
	request := func(method, endpoint string, form url.Values, csrf bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://panel.test"+endpoint, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if csrf {
			addAuthenticatedCookie(r, cookie)
		} else {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	const endpoint = "/backups/7/files"
	w := request(http.MethodGet, endpoint, nil, false)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "img/photo.bin") || !strings.Contains(w.Body.String(), f.b.SHA256) || strings.Contains(w.Body.String(), "private.sql") || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("browse %d %.350s", w.Code, w.Body.String())
	}
	for _, tc := range []struct{ query, target, label string }{
		{"?q=img", "/backups", "All backups"},
		{"?from=subscription&q=img", "/subscriptions/3?tab=backups", "Subscription backups"},
		{"?from=elsewhere", "/backups", "All backups"},
	} {
		w = request(http.MethodGet, endpoint+tc.query, nil, false)
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, `href="`+tc.target+`"`) || !strings.Contains(body, tc.label) {
			t.Errorf("archive return for %s did not reach %s", tc.query, tc.target)
		}
		if tc.label == "Subscription backups" && (!strings.Contains(body, `name="from" value="subscription"`) || !strings.Contains(body, endpoint+"?from=subscription")) {
			t.Error("search and clear should preserve subscription scope")
		}
	}
	for _, p := range []string{"/support/customers/22" + endpoint, "/backups/2/files", endpoint + "?download=../secret", endpoint + "?download=databases/private.sql"} {
		if w = request(http.MethodGet, p, nil, false); w.Code < 400 {
			t.Fatalf("unsafe response %s %d", p, w.Code)
		}
	}
	const download = endpoint + "?download=img%2Fphoto.bin"
	w = request(http.MethodGet, download, nil, false)
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Disposition"), "attachment") || !bytes.Equal(w.Body.Bytes(), []byte{0, 99, 255}) {
		t.Fatal(w.Code, w.Header())
	}
	form := url.Values{"file": {"img/photo.bin"}, "version": {f.b.SHA256}, "confirm": {"true"}}
	if w = request(http.MethodPost, endpoint, form, false); w.Code < 400 || files.staged {
		t.Fatal("CSRF accepted")
	}
	f.b.SHA256 = strings.Repeat("b", 64)
	if w = request(http.MethodGet, download, nil, false); w.Code < 400 || bytes.Contains(w.Body.Bytes(), []byte{0, 99, 255}) {
		t.Fatal("corrupt archive released")
	}
	if w = request(http.MethodPost, endpoint, form, true); w.Code != 409 || files.staged {
		t.Fatal("stale version accepted", w.Code)
	}
	f.b.SHA256 = form.Get("version")
	f.conflict = true
	if w = request(http.MethodPost, endpoint, form, true); w.Code != 409 || f.restores != 0 {
		t.Fatal("conflict accepted", w.Code)
	}
	f.conflict = false
	w = request(http.MethodPost, endpoint, form, true)
	if w.Code != 303 || w.Header().Get("Location") != "/sites/4/files?notice=backup-file-restored&path=img" || f.restores != 1 {
		t.Fatal(w.Code, w.Header(), f.restores)
	}
}
func TestBackupFilesRejectMalformedAndPaginate(t *testing.T) {
	for _, entry := range []string{"files/../outside", "files/img/photo.bin", "files//double", "files/a\nb", "files/.", "files/data\\secret", "files/\u202etest"} {
		f := newBackupArchiveFixture(t, entry)
		if data, err := inspectWebsiteArchive(&backupStream{ctx: t.Context(), service: f, source: f.b}, &web.BackupFilesView{}, "img/photo.bin"); err == nil || data != nil {
			t.Errorf("%q bypassed validation", entry)
		}
	}
	var names []string
	for i := 0; i < 70; i++ {
		names = append(names, fmt.Sprintf("files/demo%d.txt", i))
	}
	f := newBackupArchiveFixture(t, names...)
	model := web.BackupFilesView{Query: "DEMO", Page: 1}
	_, err := inspectWebsiteArchive(&backupStream{ctx: t.Context(), service: f, source: f.b}, &model, "")
	if err != nil || model.Total != 70 || len(model.Files) != 20 || model.More || model.Files[0].Path != "demo50.txt" {
		t.Fatal(model, err)
	}
}
