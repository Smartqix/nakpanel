package ops

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPHPSwitchIsolationAndConfigRestoration(t *testing.T) {
	root := t.TempDir()
	plan := SitePlan{SiteID: 7, Username: "nps4", PHPVersion: "8.4", PHPFPMSocket: "/run/nakpanel-php/site-7.sock", PHPFPMConfig: "/etc/nakpanel/php-fpm/sites/7.conf", PHPServiceUnit: "/etc/systemd/system/nakpanel-php-fpm@7.service", Docroot: "/home/nps4/domains/test.test/public_html", NginxConfig: filepath.Join(root, "site"), NginxProtectedConfig: filepath.Join(root, "protected")}
	before := []fileSnapshot{{path: plan.PHPServiceUnit, exists: true, data: []byte(RenderPHPFPMUnit(plan))}, {path: plan.PHPFPMConfig, exists: true, data: []byte(RenderPHPFPMPool(plan))}}
	if !samePool(plan, before) {
		t.Fatal("unchanged unit and pool would be restarted")
	}
	changed := plan
	changed.PHPVersion = "8.5"
	if samePool(changed, before) {
		t.Fatal("version switch skipped")
	}
	changed = plan
	changed.Limits.PHPFPMMaxChildren = 3
	if samePool(changed, before) {
		t.Fatal("policy change skipped")
	}
	tmp, pool, unit := switchPool(plan, RenderPHPFPMPool(plan), RenderPHPFPMUnit(plan))
	for _, want := range []string{"pid = /run/nakpanel-php/switch-7.pid", "listen = " + tmp.PHPFPMSocket, "user = nps4", "open_basedir] = " + plan.Docroot} {
		if !strings.Contains(pool, want) {
			t.Errorf("pool missing %s", want)
		}
	}
	for _, want := range []string{"php-fpm8.4", tmp.PHPFPMConfig, "NoNewPrivileges=yes", "ProtectSystem=strict", "KillSignal=SIGQUIT", "RuntimeMaxSec="} {
		if !strings.Contains(unit, want) {
			t.Errorf("unit missing %s", want)
		}
	}
	if strings.Contains(pool, plan.PHPFPMSocket) || strings.Contains(unit, plan.PHPFPMConfig) {
		t.Fatal("temporary pool shares live paths")
	}
	original := "fastcgi_pass unix:" + plan.PHPFPMSocket + ";\n"
	paths := []string{plan.NginxConfig, plan.NginxProtectedConfig}
	for _, path := range paths {
		if err := os.WriteFile(path, []byte(original+original), 0600); err != nil {
			t.Fatal(err)
		}
	}
	snapshots, err := snapshotFiles(paths)
	if err != nil {
		t.Fatal(err)
	}
	if err = switchVhost(plan, tmp, snapshots); err != nil {
		t.Fatal(err)
	}
	for i, path := range paths {
		b, err := os.ReadFile(path)
		if err != nil || strings.Count(string(b), "fastcgi_pass nakpanel_switch_7;") != 2 || strings.Count(string(b), "server unix:"+plan.PHPFPMSocket+" backup;") != 1-i {
			t.Fatalf("invalid temporary upstream %s %v", b, err)
		}
	}
	if err = restoreSnapshots(snapshots); err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if b, e := os.ReadFile(path); e != nil || string(b) != original+original {
			t.Fatal("failed to restore nginx file")
		}
	}
}

func TestPHPReadinessRejectsStaleSocket(t *testing.T) {
	// Darwin limits the full Unix socket path to 104 bytes.
	root, err := os.MkdirTemp("/tmp", "np-socket-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	path := filepath.Join(root, "f.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	listener.SetUnlinkOnClose(false)
	if err = waitForUnixSocket(context.Background(), path, time.Second); err != nil {
		t.Error(err)
	}
	if err = listener.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if err = waitForUnixSocket(context.Background(), path, 20*time.Millisecond); err == nil {
		t.Fatal("accepted stale socket")
	}
}

func TestAccountReconcilePreservesPublishedReadGroup(t *testing.T) {
	r := &linuxUserTestRunner{}
	m := NewLinuxOwnershipManager(r)
	for _, path := range []string{"/home/nps4/domains/test.test/public_html", "/home/nps4/.cache/composer"} {
		_ = m.ChownRecursive(context.Background(), path, "nps4")
	}
	if len(r.calls) != 2 || !strings.Contains(r.calls[0], "-- nps4 /home/") || !strings.Contains(r.calls[1], "-- nps4:nps4 /home/") {
		t.Fatal(r.calls)
	}
}

func TestManagedSwitchPreservesReleaseIsolation(t *testing.T) {
	spec := managedPHPSpec()
	plan := SitePlan{SiteID: 7, PHPFPMConfig: "/etc/nakpanel/php-fpm/sites/7.conf", PHPFPMSocket: "/run/nakpanel-php/site-7.sock"}
	root := "/home/clientabc/domains/example.test/.nakpanel/releases/41"
	pool := renderManagedFPMConfig(spec, root+"/public", plan.PHPFPMSocket)
	unit := renderManagedFPMUnit(spec, plan.PHPFPMConfig, "/private/environment", root, plan.PHPFPMSocket, false)
	tmp, switched, temporaryUnit := switchPool(plan, pool, unit)
	if !strings.Contains(switched, root) || !strings.Contains(switched, "pid = /run/nakpanel-php/switch-7.pid\n") || !strings.Contains(switched, "listen = "+tmp.PHPFPMSocket+"\n") || strings.Contains(switched, plan.PHPFPMSocket) {
		t.Fatal("temporary pool lost release boundary or reuses live socket")
	}
	for _, expected := range []string{"Slice=nakpanel-php-app-9.slice", "EnvironmentFile=/private/environment", "KillSignal=SIGQUIT", "Restart=no", "RuntimeMaxSec=180"} {
		if !strings.Contains(temporaryUnit, expected) {
			t.Errorf("missing %s", expected)
		}
	}
	if strings.Count(temporaryUnit, "-y "+tmp.PHPFPMConfig+"\n") != 2 || strings.Contains(temporaryUnit, plan.PHPFPMConfig) {
		t.Fatal("temporary service references canonical config")
	}
}
