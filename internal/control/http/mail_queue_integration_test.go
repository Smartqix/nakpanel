package panelhttp

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nakroteck/nakpanel/internal/agent/ops"
	"github.com/nakroteck/nakpanel/internal/agent/rpc"
	"github.com/nakroteck/nakpanel/internal/control/agentclient"
	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/provision"
)

// Exercise the real queue HTTP handler, manager, Unix agent transport and
// Stalwart adapter. Only the loopback management endpoint is a fixture.
func TestMailQueueHTTPThroughAgent(t *testing.T) {
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		switch r.URL.Path {
		case "/api/queue/messages/1":
			http.Error(w, "private response", 404)
		case "/api/queue/messages/2":
			http.Error(w, "private response", 503)
		case "/api/queue/messages/3":
			http.Error(w, "private response", 401)
		case "/api/queue/messages/4":
			_, _ = w.Write([]byte(`{"data":{"id":22}}`))
		case "/api/queue/messages":
			if n == 1 {
				http.Error(w, "private response", 502)
				return
			}
			_, _ = w.Write([]byte(`{"data":{"items":[{"id":42,"return_path":"operator@example.test","domains":[{"name":"remote.test","status":"scheduled"}]}],"total":1}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()
	dir, err := os.MkdirTemp("/tmp", "np-mail-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	secret := filepath.Join(dir, "fixture")
	if err := os.WriteFile(secret, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	mail := ops.NewMailProvisioner(ops.MailProvisionerOptions{ManagementURL: upstream.URL, AdminSecretPath: secret})
	socket := filepath.Join(dir, "agent.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := rpc.NewServer(rpc.NewDispatcher(nil, rpc.Options{Mail: mail}))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx, listener) }()
	defer func() {
		cancel()
		_ = listener.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	manager := provision.NewManager(nil, provision.WithMailAgent(agentclient.New(socket)))
	h, cookie := newPhase26DMailRouteTestHandler(t, auth.RoleAdmin, manager)
	for _, tc := range []struct {
		suffix string
		code   int
		calls  int32
		match  string
	}{
		{"?limit=25&state=queued", 200, 2, `"id":"42"`},
		{"/1", 404, 1, "no longer queued"},
		{"/2", 503, 2, "temporarily unavailable"},
		{"/3", 502, 1, "mail server status"},
		{"/4", 502, 1, "mail server status"},
		{"/0", 400, 0, "Invalid"},
		{"?limit=0", 400, 0, "Invalid"},
		{"?state=held", 400, 0, "Invalid"},
		{"?recipient_domain=invalid", 400, 0, "Invalid"},
	} {
		before := calls.Load()
		req := httptest.NewRequest(http.MethodGet, "https://panel.test/tools-settings/mail/queue"+tc.suffix, nil)
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		got := rec.Body.String()
		if rec.Code != tc.code || calls.Load()-before != tc.calls || !strings.Contains(got, tc.match) || strings.Contains(got, "private") || strings.Contains(got, "Stalwart") || strings.Contains(got, dir) {
			t.Errorf("queue%s: status %d, calls %d, response %s", tc.suffix, rec.Code, calls.Load()-before, got)
		}
	}
}
