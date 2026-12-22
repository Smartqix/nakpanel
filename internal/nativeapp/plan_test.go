package nativeapp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/types"
)

func fixture() (types.EnsureSubscriptionAccountReq, Identity) {
	policy := types.HostingPolicy{
		Permissions: types.HostingPermissionPolicy{Hosting: true, NodeJS: true, Python: true},
		Resources:   types.HostingResourcePolicy{CPUPercent: 90, MemoryMB: 256, MaxTasks: -1},
	}
	owner := Identity{SubscriptionID: 11, Username: "nps11", UID: 10011, GID: 10012}
	account := types.EnsureSubscriptionAccountReq{SubscriptionID: 11, Username: "nps11", HomePath: "/home/nps11", State: "active", Policy: policy,
		Domains: []types.SubscriptionDomain{{SiteID: 22, Domain: "app.example.test", DocumentRoot: "/home/nps11/domains/app.example.test/public_html", State: "active", Policy: policy}},
	}
	account.Domains[0].Policy.Resources.CPUPercent = 40
	return account, owner
}

func planFor(t *testing.T, runtime Runtime, id int64) Plan {
	t.Helper()
	account, owner := fixture()
	plan, err := (Pilot{Enabled: true}).Plan(account, owner, 22, id, runtime)
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func TestNativePlanIsDisabledAndScopeBound(t *testing.T) {
	a, owner := fixture()
	if _, err := (Pilot{}).Plan(a, owner, 22, 1, Node); !errors.Is(err, ErrDisabled) {
		t.Fatal(err)
	}
	if _, _, err := (Plan{}).Units(); !errors.Is(err, ErrDisabled) {
		t.Fatal(err)
	}
	pilot := Pilot{Enabled: true}
	for _, bad := range []struct {
		id, release int64
		runtime     Runtime
	}{{0, 1, Node}, {22, 0, Node}, {23, 1, Python}, {22, 1, "python -c"}, {22, 1, "node\nUser=root"}} {
		if _, err := pilot.Plan(a, owner, bad.id, bad.release, bad.runtime); err == nil {
			t.Fatalf("unsafe input %+v accepted", bad)
		}
	}
	for name, change := range map[string]func(*types.EnsureSubscriptionAccountReq, *Identity){
		"owner mismatch": func(a *types.EnsureSubscriptionAccountReq, i *Identity) { i.SubscriptionID++ },
		"non-tenant UID": func(a *types.EnsureSubscriptionAccountReq, i *Identity) { i.UID = 9999 },
		"high GID":       func(a *types.EnsureSubscriptionAccountReq, i *Identity) { i.GID = 60000 },
		"managed PHP site": func(a *types.EnsureSubscriptionAccountReq, i *Identity) {
			a.Domains[0].HostingMode = types.PHPHostingModeManaged
		},
		"root UID": func(a *types.EnsureSubscriptionAccountReq, i *Identity) { i.UID = 0 },
		"root account": func(a *types.EnsureSubscriptionAccountReq, i *Identity) {
			i.Username = "root"
			a.Username = "root"
			a.HomePath = "/home/root"
			a.Domains[0].DocumentRoot = "/home/root/domains/app.example.test/public_html"
		},
		"path":              func(a *types.EnsureSubscriptionAccountReq, i *Identity) { a.Domains[0].DocumentRoot += "/.." },
		"hostile hostname":  func(a *types.EnsureSubscriptionAccountReq, i *Identity) { a.Domains[0].Domain = "x.test\nUser=root" },
		"disabled site":     func(a *types.EnsureSubscriptionAccountReq, i *Identity) { a.Domains[0].State = "suspended" },
		"suspended account": func(a *types.EnsureSubscriptionAccountReq, i *Identity) { a.State = "suspended" },
		"no access":         func(a *types.EnsureSubscriptionAccountReq, i *Identity) { a.Policy.Permissions.Hosting = false },
		"ambiguous site":    func(a *types.EnsureSubscriptionAccountReq, i *Identity) { a.Domains = append(a.Domains, a.Domains[0]) },
		"active deployment": func(a *types.EnsureSubscriptionAccountReq, i *Identity) { a.Domains[0].ActiveDeploymentID = 7 },
		"mail site":         func(a *types.EnsureSubscriptionAccountReq, i *Identity) { a.Domains[0].Delivery.Mode = "mail" },
		"zero limit":        func(a *types.EnsureSubscriptionAccountReq, i *Identity) { a.Policy.Resources.CPUPercent = 0 },
		"low site quota":    func(a *types.EnsureSubscriptionAccountReq, i *Identity) { a.Domains[0].Policy.Resources.MemoryMB = 32 },
	} {
		t.Run(name, func(t *testing.T) {
			account, id := fixture()
			change(&account, &id)
			if _, err := pilot.Plan(account, id, 22, 1, Node); err == nil {
				t.Fatal("unsafe plan allowed")
			}
		})
	}
}

func TestNativeUnitsUsePrivateSocketsAndTenantLimits(t *testing.T) {
	for runtime, execLine := range map[Runtime]string{Node: "ExecStart=/usr/bin/node ./app.mjs", Python: "ExecStart=/usr/bin/python3 -I -B ./app.py"} {
		p := planFor(t, runtime, 42)
		socket, service, err := p.Units()
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range []string{"SocketMode=0660", "SocketGroup=www-data", "SocketUser=root", "ListenStream=/run/nakpanel-native/nakpanel-native-11-22-42.sock", "RemoveOnStop=yes"} {
			if !strings.Contains(socket, line+"\n") {
				t.Error(line)
			}
		}
		for _, line := range []string{execLine, "User=10011", "Group=10012", "Slice=user-10011.slice", "WorkingDirectory=/var/lib/nakpanel-native/releases/11/22/42", "TasksMax=64", "CPUQuota=40%", "MemoryMax=256M", "PrivateNetwork=yes", "RestrictAddressFamilies=AF_UNIX", "ProtectSystem=strict", "ProtectHome=yes", "CapabilityBoundingSet=", "NoNewPrivileges=yes"} {
			if !strings.Contains(service, line+"\n") {
				t.Error(line)
			}
		}
	}
}

func shortSocket(t *testing.T) string {
	t.Helper()
	root, err := os.MkdirTemp("", "np")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	return filepath.Join(root, "s")
}

func serve(t *testing.T, release int64, status int, body string) Plan {
	t.Helper()
	p := planFor(t, Python, release)
	p.socket = shortSocket(t)
	listener, err := net.Listen("unix", p.socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" || r.Host != p.domain {
			http.Error(w, "wrong site", 404)
			return
		}
		if status == 302 {
			w.Header().Set("Location", "http://127.0.0.1/")
		}
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, body)
	})}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	return p
}

func TestFailedNativeSwitchAndRollbackPreserveActiveRelease(t *testing.T) {
	var slot Slot
	ctx := context.Background()
	first := serve(t, 1, 200, "ok 1\n")
	if err := slot.Activate(ctx, 0, first); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Plan{
		serve(t, 2, 200, "ok 1\n"), serve(t, 2, 500, "ok 2\n"), serve(t, 2, 302, "ok 2\n"), serve(t, 2, 200, "ok 2\n"+strings.Repeat("x", 9000)),
	} {
		if err := slot.Activate(ctx, 1, bad); !errors.Is(err, ErrUnhealthy) {
			t.Errorf("invalid activation %v", err)
		}
	}
	second := serve(t, 2, 200, "ok 2\n")
	other := second
	other.owner.SubscriptionID++
	if err := slot.Activate(ctx, 1, other); !errors.Is(err, ErrScope) {
		t.Fatal(err)
	}
	if err := slot.Activate(ctx, 1, second); err != nil {
		t.Fatal(err)
	}
	if err := slot.Rollback(ctx, 1); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if err := os.Remove(first.socket); err != nil {
		t.Fatal(err)
	}
	if err := slot.Rollback(ctx, 2); !errors.Is(err, ErrUnhealthy) {
		t.Fatal(err)
	}
	active, revision := slot.Current()
	if active != second || revision != 2 {
		t.Fatal("unhealthy rollback replaced the working release")
	}
}

func TestConcurrentNativeActivationsCommitOnlyOneRevision(t *testing.T) {
	ctx := context.Background()
	var slot Slot
	first := serve(t, 1, 200, "ok 1\n")
	second := serve(t, 2, 200, "ok 2\n")
	if err := slot.Activate(ctx, 0, first); err != nil {
		t.Fatal(err)
	}
	third := serve(t, 3, 200, "ok 3\n")
	results := make(chan error, 2)
	for _, candidate := range []Plan{second, third} {
		go func() { results <- slot.Activate(ctx, 1, candidate) }()
	}
	wins, stale := 0, 0
	for range 2 {
		switch err := <-results; {
		case err == nil:
			wins++
		case errors.Is(err, ErrStale):
			stale++
		default:
			t.Fatal(err)
		}
	}
	if wins != 1 || stale != 1 {
		t.Fatalf("won %d, stale %d", wins, stale)
	}
	if err := slot.Rollback(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if active, revision := slot.Current(); active != first || revision != 3 {
		t.Fatal("lost rollback target")
	}
}

func TestSocketActivationAllowsColdStartAndChecksRelease(t *testing.T) {
	p := planFor(t, Node, 17)
	p.socket = shortSocket(t)
	listener, err := net.Listen("unix", p.socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(2200 * time.Millisecond):
			_, _ = fmt.Fprint(w, "ok 17\n")
		}
	})}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	if err := p.CheckStartup(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := p.Check(t.Context()); !errors.Is(err, ErrUnhealthy) {
		t.Fatalf("slow status response: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := p.CheckStartup(ctx); !errors.Is(err, ErrUnhealthy) {
		t.Fatalf("cancelled activation: %v", err)
	}
	wrong := serve(t, 18, 200, "ok 17\n")
	if err := wrong.CheckStartup(t.Context()); !errors.Is(err, ErrUnhealthy) {
		t.Fatalf("wrong release: %v", err)
	}
}
