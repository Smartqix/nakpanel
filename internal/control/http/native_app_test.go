package panelhttp

import (
	"archive/zip"
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/nativeapp"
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

func TestNativeApplicationMultipart(t *testing.T) {
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	for _, name := range []string{"app.mjs", "lib/server.js"} {
		f, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.Write([]byte("sample-code")); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		want int
	}{
		{"valid", 303}, {"with-dependencies", 303}, {"invalid-dependencies", 400}, {"duplicate-dependencies", 400}, {"review", 200}, {"missing-token", 403}, {"duplicate", 400}, {"corrupt", 400}, {"oversized", 400}, {"mixed", 400}, {"wrong-runtime", 400}, {"support", 404}, {"client", 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeNative{}
			role, name, password := auth.RoleAdmin, "admin", "NakpanelAdmin!2026"
			if tc.name == "client" {
				role, name, password = auth.RoleClient, "client", "NakpanelClient!2026"
			}
			handler, _ := newTestHandlerWithOptions(t, role, ServerOptions{NativeApps: service, Workspace: &fakeWorkspaceService{}})
			cookie := login(t, handler, name+"@nakpanel.test", password)
			var body bytes.Buffer
			w := multipart.NewWriter(&body)
			req := httptest.NewRequest(http.MethodPost, "https://panel.test/sites/7/native-app", &body)
			req.AddCookie(cookie)
			fields := map[string]string{"action": "deploy", "revision": "9", "runtime": "node", "csrf_token": csrfToken(req)}
			data := archive.Bytes()
			count := 1
			switch tc.name {
			case "review":
				fields["action"] = "review"
			case "missing-token":
				delete(fields, "csrf_token")
			case "duplicate":
				count = 2
			case "corrupt":
				data = []byte("invalid")
			case "oversized":
				data = make([]byte, types.MaxNativeArchive+1)
			case "mixed":
				fields["source"] = "another"
			case "wrong-runtime":
				fields["runtime"] = "python"
			case "support":
				fields["support_customer_id"] = "2"
			}
			for n, v := range fields {
				if err := w.WriteField(n, v); err != nil {
					t.Fatal(err)
				}
			}
			for range count {
				f, err := w.CreateFormFile("archive", "demo.zip")
				if err != nil {
					t.Fatal(err)
				}
				if _, err = f.Write(data); err != nil {
					t.Fatal(err)
				}
			}
			if strings.HasSuffix(tc.name, "-dependencies") {
				var extra bytes.Buffer
				d := zip.NewWriter(&extra)
				name := "node_modules/lib/index.js"
				if tc.name == "invalid-dependencies" {
					name = "app.mjs"
				}
				file, e := d.Create(name)
				if e != nil {
					t.Fatal(e)
				}
				if _, e = file.Write([]byte("sample-module")); e != nil {
					t.Fatal(e)
				}
				if e = d.Close(); e != nil {
					t.Fatal(e)
				}
				count := 1
				if tc.name == "duplicate-dependencies" {
					count++
				}
				for range count {
					f, e := w.CreateFormFile("dependencies", "deps.zip")
					if e != nil {
						t.Fatal(e)
					}
					if _, e = f.Write(extra.Bytes()); e != nil {
						t.Fatal(e)
					}
				}
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			req.ContentLength = int64(body.Len())
			req.Header.Set("Content-Type", w.FormDataContentType())
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want || (service.calls == 1) != (tc.want == 303) {
				t.Fatalf("code %d want %d, calls=%d", rec.Code, tc.want, service.calls)
			}
			if tc.name == "review" && (service.calls != 0 || !strings.Contains(rec.Body.String(), "No package.json") || strings.Contains(rec.Body.String(), "sample-code") || rec.Header().Get("Cache-Control") != "private, no-store") {
				t.Fatalf("review reached service or leaked source: calls=%d body=%s", service.calls, rec.Body.String())
			}
			if tc.name == "with-dependencies" {
				files, e := nativeapp.Unpack(nativeapp.Node, service.command.Archive)
				if e != nil || len(files) != 3 || string(files["node_modules/lib/index.js"]) != "sample-module" || string(files["app.mjs"]) != "sample-code" || service.command.Revision != 9 {
					t.Fatal("merged command missing dependencies")
				}
				return
			}
			if tc.want == 303 && (service.command.Revision != 9 || !bytes.Equal(service.command.Archive, archive.Bytes())) {
				t.Fatal("wrong command")
			}
		})
	}
}
