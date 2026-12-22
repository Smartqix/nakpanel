package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/nakroteck/nakpanel/internal/agent/ops"
	"github.com/nakroteck/nakpanel/internal/types"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSiteGuardUnknownOperationPreservesValidationContract(t *testing.T) {
	_, err := prepareSiteGuard(types.Request{Op: "totally_unknown_op"}, nil)
	if err == nil || !strings.Contains(err.Error(), "unknown op") {
		t.Fatalf("unknown operation must fail closed with the existing validation contract: %v", err)
	}
}

func TestSiteGuardRejectsRemovedMutation(t *testing.T) {
	parent := t.TempDir()
	if err := os.Chmod(parent, 0700); err != nil {
		t.Fatal(err)
	}
	registry := ops.NewSiteIdentityRegistry(filepath.Join(parent, "identities"))
	id := types.SiteIdentity{SiteID: 1, SubscriptionID: 2, Username: "nps2", Domain: "addon.test"}
	registry.WithCreation(context.Background(), []types.SiteIdentity{id}, func(context.Context) error { return nil })
	registry.MarkRemoved(context.Background(), 5, 1, []types.SiteIdentity{id})
	data, _ := json.Marshal(types.CreateSiteReq{SiteID: 1, SubscriptionID: 2, Username: "nps2", Domain: "addon.test", PHPVersion: "8.4"})
	if _, err := prepareSiteGuard(types.Request{Op: types.OpCreateSite, Data: data}, registry); err != nil {
		t.Fatal(err)
	}
	dispatcher := NewDispatcher(nil, Options{SiteGuard: registry})
	response := dispatcher.Dispatch(context.Background(), types.Request{ID: "stale", Op: types.OpCreateSite, Data: data})
	if response.OK {
		t.Fatal("removed mutation passed agent guard")
	}
}

func TestSiteIdentitySharedSnapshotExcludesTombstones(t *testing.T) {
	parent := t.TempDir()
	if err := os.Chmod(parent, 0700); err != nil {
		t.Fatal(err)
	}
	registry := ops.NewSiteIdentityRegistry(filepath.Join(parent, "identities"))
	id := types.SiteIdentity{SiteID: 1, SubscriptionID: 2, Username: "nps2", Domain: "addon.test"}
	sibling := id
	sibling.SiteID = 2
	sibling.Domain = "sibling.test"
	registry.WithCreation(context.Background(), []types.SiteIdentity{id, sibling}, func(context.Context) error { return nil })
	registry.MarkRemoved(context.Background(), 5, 1, []types.SiteIdentity{id})
	request := types.EnsureSubscriptionAccountReq{SubscriptionID: 2, Username: "nps2", Domains: []types.SubscriptionDomain{{SiteID: 1, Domain: id.Domain}, {SiteID: 2, Domain: sibling.Domain}}, Tasks: []types.ScheduledTask{{ID: 1, SiteID: 1, Domain: id.Domain}, {ID: 2, SiteID: 2, Domain: sibling.Domain}}}
	data, _ := json.Marshal(request)
	prepared, err := prepareSiteGuard(types.Request{Op: types.OpEnsureSubscriptionAccount, Data: data}, registry)
	if err != nil {
		t.Fatal(err)
	}
	var actual types.EnsureSubscriptionAccountReq
	if err = json.Unmarshal(prepared.request.Data, &actual); err != nil {
		t.Fatal(err)
	}
	if len(actual.Domains) != 1 || actual.Domains[0].SiteID != 2 || len(actual.Tasks) != 1 || actual.Tasks[0].SiteID != 2 {
		t.Fatalf("stale snapshot survived: %#v", actual)
	}
}

func TestSiteGuardClassifiesAllRegisteredOperations(t *testing.T) {
	set := token.NewFileSet()
	dispatcher, err := parser.ParseFile(set, "dispatcher.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := parser.ParseFile(set, "site_guard.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	collect := func(file *ast.File) map[string]bool {
		out := map[string]bool{}
		ast.Inspect(file, func(node ast.Node) bool {
			if clause, ok := node.(*ast.CaseClause); ok {
				for _, value := range clause.List {
					if selector, ok := value.(*ast.SelectorExpr); ok {
						if ident, ok := selector.X.(*ast.Ident); ok && ident.Name == "types" {
							out[selector.Sel.Name] = true
						}
					}
				}
			}
			return true
		})
		return out
	}
	classifications := collect(guard)
	for name := range collect(dispatcher) {
		if !classifications[name] {
			t.Errorf("registered RPC %s has no removal classification", name)
		}
	}
}

type heldDeployment struct {
	fakePHPApplicationProvisioner
	started chan struct{}
	release chan struct{}
}

func (p *heldDeployment) DeployPHPRelease(ctx context.Context, req types.DeployPHPReleaseReq) (types.DeployPHPReleaseResult, error) {
	close(p.started)
	<-p.release
	return p.fakePHPApplicationProvisioner.DeployPHPRelease(ctx, req)
}

type heldMalwareScan struct {
	fakeSiteProvisioner
	started chan struct{}
	release chan struct{}
}

func (p *heldMalwareScan) ScanSiteMalware(context.Context, types.SiteIdentity) (types.SiteMalwareResult, error) {
	close(p.started)
	<-p.release
	return types.SiteMalwareResult{Files: 1}, nil
}

func TestFileOperationsDuringDeployment(t *testing.T) {
	checkSiteOperationIsolation(t, types.OpDeployPHPRelease)
}

func TestFileOperationsDuringMalwareScan(t *testing.T) {
	checkSiteOperationIsolation(t, types.OpScanSiteMalware)
}

func checkSiteOperationIsolation(t *testing.T, op string) {
	t.Helper()
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	registry := ops.NewSiteIdentityRegistry(filepath.Join(root, "sites"))
	a := types.SiteIdentity{SiteID: 1, SubscriptionID: 2, Username: "nps2", Domain: "app.test"}
	b := types.SiteIdentity{SiteID: 2, SubscriptionID: 2, Username: "nps2", Domain: "static.test"}
	noop := func(context.Context) error { return nil }
	if err := registry.WithCreation(t.Context(), []types.SiteIdentity{a, b}, noop); err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	opts := Options{SiteGuard: registry, FileManager: &fakeRPCFileManager{}}
	var data any
	switch op {
	case types.OpDeployPHPRelease:
		opts.PHPApplications = &heldDeployment{started: started, release: release}
		data = types.DeployPHPReleaseReq{Application: types.PHPApplicationSpec{ApplicationID: 1, SiteID: a.SiteID, SubscriptionID: a.SubscriptionID, Domain: a.Domain, Username: a.Username}, Deployment: types.PHPDeployment{ID: 1}}
	case types.OpScanSiteMalware:
		opts.SiteProvisioner = &heldMalwareScan{started: started, release: release}
		data = a
	default:
		t.Fatalf("unexpected operation %s", op)
	}
	d := NewDispatcher(nil, opts)
	payload, err := json.Marshal(data)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan types.Response, 1)
	go func() {
		done <- d.Dispatch(t.Context(), types.Request{Op: op, ID: "operation", Data: payload})
	}()
	select {
	case <-started:
	case resp := <-done:
		t.Fatalf("%s rejected: %v", op, resp.Error)
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatalf("%s never started", op)
	}
	defer func() {
		close(release)
		if resp := <-done; !resp.OK {
			t.Errorf("%s failed: %v", op, resp.Error)
		}
	}()
	create := func(id types.SiteIdentity, request string) types.Response {
		t.Helper()
		data, err := json.Marshal(types.FileCreateReq{SiteID: id.SiteID, Username: id.Username, Domain: id.Domain, Path: "check.txt", Kind: types.FileKindFile})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		defer cancel()
		return d.Dispatch(ctx, types.Request{Op: types.OpCreateFileEntry, ID: request, Data: data})
	}
	if resp := create(b, "sibling"); !resp.OK {
		t.Errorf("sibling blocked: %s", resp.Error)
	}
	if resp := create(a, "busy"); resp.OK || resp.ErrorCode != types.ErrorSiteFilesBusy {
		t.Errorf("same site should return busy before the client deadline: %+v", resp)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := registry.WithRemoval(ctx, 4, 1, []types.SiteIdentity{b}, noop); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("site removal fence lost: %v", err)
	}
}

func TestNativeAppUsesOneMatchingExistingSite(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	registry := ops.NewSiteIdentityRegistry(filepath.Join(root, "ids"))
	id := types.SiteIdentity{SiteID: 11, SubscriptionID: 2, Username: "nps2", Domain: "native.example.test"}
	if err := registry.WithCreation(t.Context(), []types.SiteIdentity{id}, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	dispatch := NewDispatcher(nil, Options{SiteGuard: registry, SiteProvisioner: ops.NewSiteProvisioner(ops.SiteProvisionerOptions{})})
	account := types.EnsureSubscriptionAccountReq{SubscriptionID: 2, Username: id.Username, Domains: []types.SubscriptionDomain{{SiteID: 11, Domain: id.Domain}}}
	invoke := func(requestID string) types.Response {
		data, err := json.Marshal(types.NativeRequest{Account: account, Command: types.NativeCommand{Action: "deploy"}})
		if err != nil {
			t.Fatal(err)
		}
		return dispatch.Dispatch(t.Context(), types.Request{ID: requestID, Op: types.OpNativeApp, Data: data})
	}
	// Invalid source is rejected after acquiring the lease, before any mutation.
	if response := invoke("matching"); response.OK || !strings.Contains(response.Error, "invalid native application action") {
		t.Fatal(response)
	}
	account.SubscriptionID = 3
	if response := invoke("other"); response.OK || strings.Contains(response.Error, "invalid native application action") {
		t.Fatal(response)
	}
	account.SubscriptionID = 2
	if err := registry.MarkRemoved(t.Context(), 5, 1, []types.SiteIdentity{id}); err != nil {
		t.Fatal(err)
	}
	if response := invoke("removed"); response.OK || strings.Contains(response.Error, "invalid native application action") {
		t.Fatal(response)
	}
	account.Domains = append(account.Domains, account.Domains[0])
	if response := invoke("ambiguous"); response.OK || !strings.Contains(response.Error, "one managed website") {
		t.Fatal(response)
	}
}

type provisioningDeadlineGuard struct {
	SiteIdentityGuard
	remaining time.Duration
}

func (g *provisioningDeadlineGuard) WithCreation(ctx context.Context, _ []types.SiteIdentity, _ func(context.Context) error) error {
	if deadline, ok := ctx.Deadline(); ok {
		g.remaining = time.Until(deadline)
	}
	return errors.New("test stopped before write")
}

func TestCreateSiteDeadlineIncludesWaitingForLease(t *testing.T) {
	guard := &provisioningDeadlineGuard{}
	dispatcher := NewDispatcher(nil, Options{SiteGuard: guard})
	data, _ := json.Marshal(types.CreateSiteReq{SiteID: 1, SubscriptionID: 2, Username: "nps2", Domain: "slow.test", PHPVersion: "8.4"})
	dispatcher.Dispatch(context.Background(), types.Request{Op: types.OpCreateSite, ID: "test", Data: data})
	if guard.remaining <= time.Minute || guard.remaining > types.SiteProvisionTimeout {
		t.Fatalf("lease deadline = %v", guard.remaining)
	}
}
