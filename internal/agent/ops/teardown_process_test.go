package ops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/types"
)

type teardownExitError int

func (e teardownExitError) Error() string { return "injected command exit" }
func (e teardownExitError) ExitCode() int { return int(e) }

type accountTeardownRunner struct {
	uid        string
	busy       bool
	missing    bool
	failKill   bool
	ignoreTERM bool
	calls      [][]string
}

func (r *accountTeardownRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.calls = append(r.calls, append([]string{name}, args...))
	switch name {
	case "id":
		if r.missing {
			return nil, teardownExitError(1)
		}
		return []byte(r.uid + "\n"), nil
	case "getent":
		return nil, teardownExitError(2)
	case "pgrep":
		if r.busy {
			return []byte("1379290\n"), nil
		}
		return nil, teardownExitError(1)
	case "pkill":
		if r.failKill {
			return nil, teardownExitError(2)
		}
		if !r.ignoreTERM || strings.Contains(strings.Join(args, " "), "KILL") {
			r.busy = false
		}
	case "userdel":
		if r.busy {
			return []byte("user currently used by busy process"), errors.New("user busy")
		}
		r.missing = true
	}
	return nil, nil
}

func accountTeardownFixture(t *testing.T, runner CommandRunner) (*SubscriptionTeardownProvisioner, types.TeardownSubscriptionReq, []string) {
	t.Helper()
	root := t.TempDir()
	homeRoot := filepath.Join(root, "home")
	home := filepath.Join(homeRoot, "nps4")
	paths := []string{home}
	for _, path := range paths {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "sentinel"), []byte("private"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(homeRoot, "nps5"), 0o700); err != nil {
		t.Fatal(err)
	}
	p := NewSubscriptionTeardownProvisioner(SubscriptionTeardownOptions{HomeRoot: homeRoot, SystemdUnitDir: filepath.Join(root, "units"), TaskStateDir: filepath.Join(root, "tasks"), SSHConfigDir: filepath.Join(root, "ssh"), AuthorizedKeysDir: filepath.Join(root, "keys"), Runner: runner})
	return p, types.TeardownSubscriptionReq{SubscriptionID: 4, Username: "nps4", HomePath: home}, paths
}

func TestTeardownStopsOrphanedAccountProcess(t *testing.T) {
	runner := &accountTeardownRunner{uid: "990", busy: true}
	p, req, paths := accountTeardownFixture(t, runner)
	if _, err := p.TeardownSubscription(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("account data remains: %s, %v", path, err)
		}
	}
	if _, err := os.Stat(filepath.Join(p.homeRoot, "nps5")); err != nil {
		t.Fatal("another subscription's home was removed")
	}
	seenKill, seenDelete := false, false
	for _, call := range runner.calls {
		if call[0] == "pkill" {
			if !strings.Contains(strings.Join(call, " "), "--uid 990") {
				t.Fatalf("shutdown is not UID bounded: %v", call)
			}
			seenKill = true
		}
		if call[0] == "userdel" {
			if !seenKill || strings.Join(call, " ") != "userdel -- nps4" {
				t.Fatalf("unsafe/early user deletion: %v", call)
			}
			seenDelete = true
		}
	}
	if !seenKill || !seenDelete {
		t.Fatalf("busy cleanup/user deletion missing: %v", runner.calls)
	}
}

func TestTeardownRejectsUnsafeUIDBeforeDeletion(t *testing.T) {
	for _, uid := range []string{"0", "-1", "4294967295", "not-a-uid", ""} {
		runner := &accountTeardownRunner{uid: uid}
		p, req, paths := accountTeardownFixture(t, runner)
		if _, err := p.TeardownSubscription(context.Background(), req); err == nil {
			t.Fatalf("unsafe UID %q accepted", uid)
		}
		for _, path := range paths {
			if _, err := os.Stat(path); err != nil {
				t.Fatal("identity failure removed account data")
			}
		}
		for _, call := range runner.calls {
			if call[0] == "pkill" || call[0] == "userdel" {
				t.Fatalf("unsafe UID reached destructive command: %v", call)
			}
		}
	}
}

func TestTeardownProcessShutdownEscalatesOnlyValidatedUID(t *testing.T) {
	runner := &accountTeardownRunner{uid: "990", busy: true, ignoreTERM: true}
	p, _, _ := accountTeardownFixture(t, runner)
	if err := p.stopAccountProcesses(context.Background(), "nps4", 990, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	var signals []string
	for _, call := range runner.calls {
		if call[0] == "pkill" {
			if strings.Join(call[3:], " ") != "--uid 990 --" {
				t.Fatalf("unbounded escalation: %v", call)
			}
			signals = append(signals, call[2])
		}
	}
	if strings.Join(signals, " ") != "TERM KILL" {
		t.Fatalf("unexpected escalation: %v", signals)
	}
}

func TestTeardownProcessShutdownRejectsChangedUID(t *testing.T) {
	runner := &accountTeardownRunner{uid: "991", busy: true}
	p, _, _ := accountTeardownFixture(t, runner)
	if err := p.stopAccountProcesses(context.Background(), "nps4", 990, time.Millisecond); err == nil {
		t.Fatal("changed UID accepted")
	}
	for _, call := range runner.calls {
		if call[0] != "id" {
			t.Fatalf("changed UID reached shutdown: %v", call)
		}
	}
}

func TestTeardownProcessShutdownFailurePreservesDataAndUser(t *testing.T) {
	runner := &accountTeardownRunner{uid: "990", busy: true, failKill: true}
	p, req, paths := accountTeardownFixture(t, runner)
	if _, err := p.TeardownSubscription(context.Background(), req); err == nil {
		t.Fatal("shutdown failure ignored")
	}
	for _, path := range paths {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("shutdown failure lost data: %s", path)
		}
	}
	for _, call := range runner.calls {
		if call[0] == "userdel" {
			t.Fatal("user deletion bypassed failed process shutdown")
		}
	}
}

func TestTeardownAbsentUserAndHomeIsIdempotent(t *testing.T) {
	runner := &accountTeardownRunner{uid: "990", missing: true}
	p, req, paths := accountTeardownFixture(t, runner)
	if err := os.RemoveAll(req.HomePath); err != nil {
		t.Fatal(err)
	}
	for pass := 0; pass < 2; pass++ {
		if _, err := p.TeardownSubscription(context.Background(), req); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range paths {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("retry left data: %s", path)
		}
	}
	for _, call := range runner.calls {
		if call[0] == "pkill" || call[0] == "userdel" {
			t.Fatal("absent user retry targeted a possibly reused UID")
		}
	}
}
