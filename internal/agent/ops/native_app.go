package ops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/nakroteck/nakpanel/internal/nativeapp"
	"github.com/nakroteck/nakpanel/internal/types"
)

func (s nativeState) plan(a types.EnsureSubscriptionAccountReq) (nativeapp.Plan, error) {
	return (nativeapp.Pilot{Enabled: true}).Plan(a, s.Owner, s.SiteID, s.Current.ID, s.Current.Runtime)
}

func (s nativeState) status(enabled bool) types.NativeStatus {
	return types.NativeStatus{Enabled: enabled, Revision: s.Revision, Running: s.Running, ReleaseID: s.Current.ID, PreviousID: s.Previous.ID, PreviousRuntime: string(s.Previous.Runtime), Runtime: string(s.Current.Runtime), Packaged: s.Current.PackageSHA256 != ""}
}

// A different generation, disabled vhost or intervening reconciliation must
// never cause an automatic publication. An administrator can start it later.
func (s nativeState) heldRouteMatches(plan SitePlan) bool {
	link, err := os.Readlink(plan.NginxEnabled)
	if err != nil {
		return false
	}
	if !filepath.IsAbs(link) {
		link = filepath.Join(filepath.Dir(plan.NginxEnabled), link)
	}
	if filepath.Clean(link) != plan.NginxConfig {
		return false
	}
	data, err := os.ReadFile(plan.NginxConfig)
	return err == nil && strings.Contains(string(data), "        "+nativeapp.HeldRoute(s.unit(s.Current.ID))+"\n")
}

func (s nativeState) change(c types.NativeCommand, rev int64) (nativeState, error) {
	if c.Revision != s.Revision {
		return s, nativeapp.ErrStale
	}
	if c.Action != "deploy" && s.Current.ID == 0 {
		return s, errors.New("no native release")
	}
	switch c.Action {
	case "deploy":
		s.Previous = s.Current
		s.Current = nativeRelease{ID: rev, Runtime: nativeapp.Runtime(c.Runtime)}
	case "rollback":
		if s.Previous.ID == 0 {
			return s, errors.New("no previous native release")
		}
		s.Current, s.Previous = s.Previous, s.Current
	case "start":
		if s.Running {
			return s, nativeapp.ErrStale
		}
	case "stop":
	case "remove":
		return nativeState{}, nil
	default:
		return s, errors.New("invalid native change")
	}
	s.RecoveryPending = false
	s.Running = c.Action != "stop"
	s.Revision = rev
	return s, nil
}

func verifyNativeRelease(dir string, release nativeRelease, gid int) error {
	var inventory nativeapp.Inventory
	err := filepath.WalkDir(dir, func(file string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if release.PackageSHA256 != "" {
				st, ok := info.Sys().(*syscall.Stat_t)
				if !ok || int(st.Gid) != gid || info.Mode().Perm() != 0750 {
					return nativeapp.ErrPackage
				}
			}
			if !siteIdentityOwnedByAgent(info) || info.Mode().Perm()&0022 != 0 || name != "." && !nativeapp.PackagePath(name, true) {
				return nativeapp.ErrPackage
			}
			return nil
		}
		if err = nativeFile(file, nativeapp.MaxPackageFileBytes, gid); err != nil {
			return err
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		return inventory.Add(name, data)
	})
	if err != nil {
		return err
	}
	if !inventory.Match(release) {
		return nativeapp.ErrPackage
	}
	return nil
}

func (p *SiteProvisioner) startNative(ctx context.Context, state nativeState, plan nativeapp.Plan, files map[string][]byte) error {
	dir := plan.ReleaseDirectory()
	if err := nativeDirs(filepath.Dir(dir), true); err != nil {
		return err
	}
	if len(files) > 0 {
		if err := os.Mkdir(dir, 0700); err != nil {
			return err
		}
		// Python's isolated importer enumerates package directories. Only the
		// subscription group can read this tree, which stays root-owned.
		ready := make(map[string]bool)
		for name, data := range files {
			if !nativeapp.PackagePath(name, false) {
				return nativeapp.ErrPackage
			}
			dest := filepath.Join(dir, name)
			if err := nativeDirs(filepath.Dir(dest), true); err != nil {
				return err
			}
			for d := filepath.Dir(dest); d != filepath.Dir(dir) && !ready[d]; d = filepath.Dir(d) {
				if err := os.Chown(d, 0, state.Owner.GID); err != nil {
					return err
				}
				if err := os.Chmod(d, 0750); err != nil {
					return err
				}
				ready[d] = true
			}
			if err := writeFileAtomic(dest, data, 0640); err != nil {
				return err
			}
			if err := os.Chown(dest, 0, state.Owner.GID); err != nil {
				return err
			}
		}
	}
	if err := verifyNativeRelease(dir, state.Current, state.Owner.GID); err != nil {
		return err
	}
	if err := nativeDirs(nativeUnits, false); err != nil {
		return err
	}
	if err := nativeDirs(filepath.Dir(plan.SocketPath()), true); err != nil {
		return err
	}
	socket, service, err := plan.Units()
	if err != nil {
		return err
	}
	for suffix, body := range map[string]string{".socket": socket, ".service": service} {
		if err = writeFileAtomic(filepath.Join(nativeUnits, plan.UnitName()+suffix), []byte(body), 0644); err != nil {
			return err
		}
	}
	unit := plan.UnitName() + ".socket"
	if err = nativeSystemctl(ctx, p.runner, "daemon-reload"); err != nil {
		return err
	}
	if err = nativeSystemctl(ctx, p.runner, "start", unit); err != nil {
		return err
	}
	if err = plan.CheckStartup(ctx); err != nil {
		return err
	}
	return nativeSystemctl(ctx, p.runner, "enable", "--no-reload", unit)
}

// NativeApp is called with an existing website lease. Nothing under the
// subscription home is opened as application source, even during rollback.
func (p *SiteProvisioner) NativeApp(ctx context.Context, r types.NativeRequest) (out types.NativeStatus, err error) {
	a, c := r.Account, r.Command
	if err = c.Validate(); err != nil {
		return out, err
	}
	if len(a.Domains) != 1 || a.Domains[0].SiteID <= 0 || a.Domains[0].Delivery.Mode != "" || a.Domains[0].HostingMode != types.PHPHostingModeClassic {
		return out, nativeapp.ErrScope
	}
	if err = ValidateSubscriptionAccountRequest(a, "/home"); err != nil {
		return out, err
	}
	d := a.Domains[0]
	enabled := nativeEnabled()
	siteConfigMutationMu.Lock()
	defer siteConfigMutationMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	current, err := readNative(d.SiteID, a.Username, d.Domain)
	if err != nil {
		return out, err
	}
	if current.SiteID != 0 && current.Owner.SubscriptionID != a.SubscriptionID {
		return out, nativeapp.ErrScope
	}
	if r.Recovery && (c.Action != "start" || !current.RecoveryPending || current.Running || current.Revision != c.Revision) {
		return out, nativeapp.ErrStale
	}
	out = current.status(enabled)
	if c.Action == "status" {
		if current.Running && enabled {
			owner, e := nativeOwner(a)
			plan, planErr := current.plan(a)
			out.Healthy = e == nil && owner == current.Owner && planErr == nil && plan.Check(ctx) == nil
		}
		return out, nil
	}
	if err = nativePlatform(); err != nil {
		return out, err
	}
	if !enabled && c.Action != "stop" && c.Action != "remove" {
		return out, nativeapp.ErrDisabled
	}
	if c.Revision != current.Revision {
		return out, nativeapp.ErrStale
	}
	if current.SiteID == 0 && c.Action == "remove" {
		return out, disableNative(ctx, p.runner, d.SiteID, a.SubscriptionID, a.Username, d.Domain, true)
	}
	owner, err := nativeOwner(a)
	if err != nil {
		return out, err
	}
	if current.SiteID != 0 && current.Owner != owner {
		return out, nativeapp.ErrScope
	}
	current.SiteID, current.Owner, current.Domain = d.SiteID, owner, d.Domain
	next, err := current.change(c, max(time.Now().UnixMicro(), current.Revision+1))
	if err != nil {
		return out, err
	}
	var files map[string][]byte
	if len(c.Archive) > 0 {
		files, err = nativeapp.Unpack(next.Current.Runtime, c.Archive)
		if err != nil {
			return out, err
		}
		var inventory nativeapp.Inventory
		for name, data := range files {
			if err = inventory.Add(name, data); err != nil {
				return out, err
			}
		}
		next.Current.PackageSHA256 = inventory.Sum()
	} else if c.Action == "deploy" {
		files = map[string][]byte{nativeapp.EntryPoint(next.Current.Runtime): []byte(c.Source)}
	}
	sitePlan, err := NewSitePlan(types.CreateSiteReq{SiteID: d.SiteID, SubscriptionID: a.SubscriptionID, Username: a.Username, Domain: d.Domain, SharedAccount: true, PHPVersion: d.CurrentPHPVersion, Limits: siteLimitsFromPolicy(d.Policy)}, p.paths)
	if err != nil {
		return out, err
	}
	if err = nativeDirs(filepath.Dir(sitePlan.NginxConfig), false); err != nil {
		return out, err
	}
	if err = nativeFile(sitePlan.NginxConfig, 1<<20, 0); err != nil {
		return out, err
	}
	if r.Recovery && !current.heldRouteMatches(sitePlan) {
		return out, nativeapp.ErrStale
	}
	installed, cert, key, redirect, suspended, err := existingCertificateRuntime(sitePlan)
	if err != nil {
		return out, err
	}
	if installed.Docroot != d.DocumentRoot || (next.Running && suspended) {
		return out, nativeapp.ErrScope
	}
	if p.nginxTest == nil || p.reloader == nil {
		return out, errors.New("nginx controller unavailable")
	}
	var candidate nativeapp.Plan
	if next.Running {
		candidate, err = next.plan(a)
		if err != nil {
			return out, err
		}
	}
	if err = nativeDirs(nativeRoot, true); err != nil {
		return out, err
	}
	if err = current.prune(ctx, p.runner, current); err != nil {
		return out, err
	}
	snapshots, err := snapshotFiles([]string{sitePlan.NginxConfig, nativeStatePath(d.SiteID)})
	if err != nil {
		return out, err
	}
	switched := false
	defer func() {
		if switched {
			return
		}
		recovery, done := context.WithTimeout(context.Background(), 15*time.Second)
		defer done()
		err = errors.Join(err, restoreSnapshots(snapshots), p.reloader.ReloadService(recovery, "nginx"), current.prune(recovery, p.runner, current))
	}()
	if next.Running {
		if r.Recovery {
			// Restore the shared subscription limits before the first recovered process.
			accountProvisioner := NewSubscriptionAccountProvisioner(SubscriptionAccountProvisionerOptions{})
			if err = accountProvisioner.renderUserSlice(owner.UID, a.Policy.Resources); err != nil {
				return out, err
			}
		}
		if err = p.startNative(ctx, next, candidate, files); err != nil {
			return out, err
		}
	}
	sitePlan.native = next
	config := renderCertificateRuntime(sitePlan, cert, key, redirect, suspended)
	if err = writeFileAtomic(sitePlan.NginxConfig, []byte(config), 0600); err != nil {
		return out, err
	}
	if err = p.nginxTest.TestNginxConfig(ctx); err != nil {
		return out, err
	}
	if next.SiteID != 0 {
		err = next.save()
	} else {
		err = os.Remove(nativeStatePath(d.SiteID))
	}
	if err != nil {
		return out, err
	}
	if err = p.reloader.ReloadService(ctx, "nginx"); err != nil {
		return out, err
	}
	switched = true
	out = next.status(enabled)
	out.Healthy = next.Running
	// Retire the old generation only after a successful reload. Always finish
	// cleanup even if the browser disconnects after the switch.
	cleanup, done := context.WithTimeout(context.Background(), 15*time.Second)
	defer done()
	if current.Running {
		time.Sleep(300 * time.Millisecond)
	}
	return out, current.prune(cleanup, p.runner, next)
}

func renderNativeVHost(plan SitePlan, cert, key string, redirect bool) string {
	listen := "    listen 80;\n    listen [::]:80;\n"
	prefix := ""
	if cert != "" {
		if redirect {
			prefix = fmt.Sprintf("server {\n%s    server_name %s;\n%s\n    location / { return 301 https://$host$request_uri; }\n}\n", listen, nginxServerNames(plan), renderNginxACMEChallenge(plan))
			listen = ""
		}
		listen += fmt.Sprintf("    listen 443 ssl;\n    listen [::]:443 ssl;\n    ssl_certificate %s;\n    ssl_certificate_key %s;\n    ssl_protocols TLSv1.2 TLSv1.3;\n", cert, key)
	}
	// Protected directories retain their existing authenticated handlers.
	plan.Limits.StaticCache = false
	route := "return 503;"
	if plan.native.Running {
		route = strings.Join([]string{
			"proxy_set_header Host $host;",
			"proxy_set_header X-Real-IP $remote_addr;",
			"proxy_set_header X-Forwarded-For $remote_addr;",
			"proxy_set_header X-Forwarded-Proto $scheme;",
			"proxy_ignore_headers X-Accel-Redirect;",
			"proxy_pass http://unix:" + plan.native.socket() + ":;",
		}, "\n        ")
	}
	return fmt.Sprintf(`%sserver {
%s    server_name %s;
    root %s;
%s
    access_log %s;
    error_log %s;
%s
    location / {
%s
        %s
    }
}
`, prefix, listen, nginxServerNames(plan), plan.Docroot, renderNginxServerControls(plan), plan.NginxAccessLog, plan.NginxErrorLog, renderNginxACMEChallenge(plan), renderNginxLocationControls(plan), route)
}
