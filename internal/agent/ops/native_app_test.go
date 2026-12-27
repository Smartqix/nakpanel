package ops

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/nativeapp"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestNativeSwitch(t *testing.T) {
	s := nativeState{SiteID: 12, Domain: "app.example.test", Owner: nativeapp.Identity{SubscriptionID: 23}}
	next := func(action, runtime string, rev int64) {
		var err error
		s, err = s.change(types.NativeCommand{Action: action, Runtime: runtime, Revision: s.Revision}, rev)
		if err != nil {
			t.Fatal(err)
		}
	}
	next("deploy", "node", 1)
	next("deploy", "python", 2)
	if _, err := s.change(types.NativeCommand{Action: "rollback", Revision: 1}, 3); !errors.Is(err, nativeapp.ErrStale) {
		t.Fatal(err)
	}
	next("rollback", "", 3)
	if s.Current.ID != 1 || s.Previous.ID != 2 || !s.Running {
		t.Fatal(s)
	}
	plan := SitePlan{native: s, Domain: s.Domain}
	for _, conf := range []string{RenderNginxVHost(plan), RenderNginxRuntimeVHost(plan, "/cert", "/key", true), RenderNginxTLSVHost(plan, "/cert", "/key")} {
		if strings.Contains(conf, "fastcgi_pass") || !strings.Contains(conf, "proxy_pass http://unix:/run/nakpanel-native/nakpanel-native-23-12-1.sock:;") || !strings.Contains(conf, "/.well-known/acme-challenge/") {
			t.Error(conf)
		}
	}
	next("stop", "", 4)
	plan.native = s
	if conf := RenderNginxVHost(plan); !strings.Contains(conf, "return 503;") || strings.Contains(conf, "proxy_pass") {
		t.Error(conf)
	}
	next("start", "", 5)
	next("remove", "", 6)
	if s.SiteID != 0 {
		t.Fatal(s)
	}
}

func TestNativeRejectsLinksAndOversizedFiles(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "app.py")
	link := filepath.Join(dir, "link")
	if err := os.WriteFile(file, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := nativeFile(file, 4, os.Getegid()); err != nil {
		t.Fatal(err)
	}
	if err := nativeFile(file, 3, os.Getegid()); err == nil {
		t.Fatal("oversized file accepted")
	}
	if err := os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	if err := nativeFile(link, 4, os.Getegid()); err == nil {
		t.Fatal("symlink accepted")
	}
	if err := os.Link(file, filepath.Join(dir, "second")); err != nil {
		t.Fatal(err)
	}
	if err := nativeFile(file, 4, os.Getegid()); err == nil {
		t.Fatal("hard link accepted")
	}
}

func TestNativeCommandBoundaries(t *testing.T) {
	for _, c := range []types.NativeCommand{
		{Action: "deploy", Runtime: "php", Source: "a"},
		{Action: "deploy", Runtime: "node", Source: "  "},
		{Action: "deploy", Runtime: "python", Source: "abc\x00"},
		{Action: "deploy", Runtime: "node", Source: strings.Repeat("a", types.MaxNativeSource+1)},
		{Action: "rollback", Runtime: "node"},
		{Action: "stop", Source: "oops"},
		{Action: "start", Revision: -1},
		{Action: "exec"},
	} {
		if err := c.Validate(); err == nil {
			t.Fatalf("invalid %q accepted", c.Action)
		}
	}
}

func TestNativeResumeRequiresSameEnabledGeneration(t *testing.T) {
	dir := t.TempDir()
	plan := SitePlan{NginxConfig: filepath.Join(dir, "available"), NginxEnabled: filepath.Join(dir, "enabled")}
	s := nativeState{SiteID: 22, Owner: nativeapp.Identity{SubscriptionID: 11}, Current: nativeRelease{ID: 4, Runtime: nativeapp.Node}, RecoveryPending: true, Revision: 5}
	if err := os.Symlink(plan.NginxConfig, plan.NginxEnabled); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"return 503;", nativeapp.HeldRoute("nakpanel-native-11-22-40"), nativeapp.HeldRoute("nakpanel-native-11-22-4")} {
		if err := os.WriteFile(plan.NginxConfig, []byte("        "+route+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		if s.heldRouteMatches(plan) != (route == nativeapp.HeldRoute("nakpanel-native-11-22-4")) {
			t.Fatal(route)
		}
	}
	if err := os.Remove(plan.NginxEnabled); err != nil {
		t.Fatal(err)
	}
	if s.heldRouteMatches(plan) {
		t.Fatal("disabled vhost would resume")
	}
	next, err := s.change(types.NativeCommand{Action: "start", Revision: 5}, 6)
	if err != nil || !next.Running || next.RecoveryPending {
		t.Fatalf("selection %+v, %v", next, err)
	}
}

func TestNativePackageVerifiedBeforeActivation(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "lib"), 0750); err != nil {
		t.Fatal(err)
	}
	var inventory nativeapp.Inventory
	for name, data := range map[string]string{"app.mjs": "import './lib/serve.js'", "lib/serve.js": "// server"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0640); err != nil {
			t.Fatal(err)
		}
		if err := inventory.Add(name, []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	release := nativeRelease{Runtime: nativeapp.Node, PackageSHA256: inventory.Sum()}
	if err := verifyNativeRelease(dir, release, os.Getegid()); err != nil {
		t.Fatal(err)
	}
	if err := verifyNativeRelease(dir, release, os.Getegid()+1); err == nil {
		t.Fatal("wrong group")
	}
	helper := filepath.Join(dir, "lib", "serve.js")
	if err := os.WriteFile(helper, []byte("changed"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := verifyNativeRelease(dir, release, os.Getegid()); err == nil {
		t.Fatal("changed module")
	}
	if err := os.Remove(helper); err != nil {
		t.Fatal(err)
	}
	if err := verifyNativeRelease(dir, release, os.Getegid()); err == nil {
		t.Fatal("missing module")
	}
	if err := os.Symlink("../app.mjs", helper); err != nil {
		t.Fatal(err)
	}
	if err := verifyNativeRelease(dir, release, os.Getegid()); err == nil {
		t.Fatal("linked module")
	}
}

func TestRetireNativeReleaseClearsOnlyItsFailedUnits(t *testing.T) {
	runner := &accountTestRunner{}
	state := nativeState{SiteID: 66, Owner: nativeapp.Identity{SubscriptionID: 19}}
	if err := state.retireUnits(t.Context(), runner, 456, true, true); err != nil {
		t.Fatal(err)
	}
	want := []string{"systemctl disable --now nakpanel-native-19-66-456.socket", "systemctl stop nakpanel-native-19-66-456.service", "systemctl reset-failed nakpanel-native-19-66-456.socket nakpanel-native-19-66-456.service"}
	if strings.Join(runner.calls, "\n") != strings.Join(want, "\n") {
		t.Fatal(runner.calls)
	}
	runner.calls = nil
	if err := state.retireUnits(t.Context(), runner, 456, false, false); err != nil || len(runner.calls) > 0 {
		t.Fatal(err, runner.calls)
	}
}
