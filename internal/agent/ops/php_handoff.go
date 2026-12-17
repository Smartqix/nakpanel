package ops

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func matchesPHPArtifacts(before []fileSnapshot, desired map[string]string) bool {
	matched := 0
	for _, f := range before {
		if data, ok := desired[f.path]; ok {
			if !f.exists || f.isSymlink || string(f.data) != data {
				return false
			}
			matched++
		}
	}
	return matched == len(desired)
}

func samePool(plan SitePlan, before []fileSnapshot) bool {
	return matchesPHPArtifacts(before, map[string]string{plan.PHPFPMConfig: RenderPHPFPMPool(plan), plan.PHPServiceUnit: RenderPHPFPMUnit(plan)})
}

func socketListening(ctx context.Context, path string) bool {
	d := net.Dialer{Timeout: 250 * time.Millisecond}
	c, err := d.DialContext(ctx, "unix", path)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

func waitForUnixSocket(ctx context.Context, path string, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	for !socketListening(ctx, path) {
		select {
		case <-ctx.Done():
			return fmt.Errorf("wait for listening PHP-FPM socket %q: %w", path, ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
	return nil
}

// Called under siteConfigMutationMu after checking the new pool and vhost.
// A healthy unchanged dedicated service must survive account reconciliation.
func (p *SiteProvisioner) applySitePHP(ctx context.Context, plan SitePlan, before []fileSnapshot) error {
	if plan.SiteID <= 0 || plan.PHPFPMSocket != fmt.Sprintf("/run/nakpanel-php/site-%d.sock", plan.SiteID) || plan.PHPServiceUnit == "" {
		return p.reloader.ReloadService(ctx, plan.PHPServiceName)
	}
	restart := func() error {
		if err := p.reloader.ReloadService(ctx, plan.PHPServiceName); err != nil {
			return err
		}
		return waitForUnixSocket(ctx, plan.PHPFPMSocket, 5*time.Second)
	}
	if !socketListening(ctx, plan.PHPFPMSocket) {
		return restart()
	}
	if samePool(plan, before) {
		if _, err := p.runner.Run(ctx, "systemctl", "is-active", "--quiet", plan.PHPServiceName); err == nil {
			_, err = p.runner.Run(ctx, "systemctl", "enable", plan.PHPServiceName)
			return err
		}
	}
	return p.handoffPHP(ctx, plan, RenderPHPFPMPool(plan), RenderPHPFPMUnit(plan), restart)
}

func switchPool(plan SitePlan, pool, unit string) (SitePlan, string, string) {
	tmp := plan
	prefix := fmt.Sprintf("/run/nakpanel-php/switch-%d", plan.SiteID)
	tmp.PHPFPMSocket = prefix + ".sock"
	tmp.PHPFPMConfig = prefix + ".conf"
	tmp.PHPServiceName = fmt.Sprintf("nakpanel-php-switch-%d.service", plan.SiteID)
	tmp.PHPServiceUnit = filepath.Join("/run/systemd/system", tmp.PHPServiceName)
	pid := strings.TrimSuffix(plan.PHPFPMSocket, ".sock") + ".pid"
	pool = strings.Replace(pool, "pid = "+pid, "pid = "+prefix+".pid", 1)
	pool = strings.Replace(pool, "listen = "+plan.PHPFPMSocket, "listen = "+tmp.PHPFPMSocket, 1)
	unit = strings.ReplaceAll(unit, "-y "+plan.PHPFPMConfig, "-y "+tmp.PHPFPMConfig)
	unit = strings.Replace(unit, "Restart=on-failure", "Restart=no\nRuntimeMaxSec=180", 1)
	return tmp, pool, unit
}

// Use the same tenant restrictions for the temporary pool. Keep the canonical
// socket as fallback so even a reboot between config writes can serve traffic.
func switchVhost(plan, tmp SitePlan, files []fileSnapshot) error {
	name := fmt.Sprintf("nakpanel_switch_%d", plan.SiteID)
	upstream := fmt.Sprintf("upstream %s {\n    server unix:%s;\n    server unix:%s backup;\n}\n", name, tmp.PHPFPMSocket, plan.PHPFPMSocket)
	from := "fastcgi_pass unix:" + plan.PHPFPMSocket + ";"
	if len(files) == 0 || files[0].path != plan.NginxConfig || !strings.Contains(string(files[0].data), from) {
		return errors.New("missing dedicated PHP upstream")
	}
	for i, f := range files {
		if f.isSymlink {
			return errors.New("unexpected symlink in PHP handoff")
		}
		if !f.exists || !strings.Contains(string(f.data), from) {
			continue
		}
		config := strings.ReplaceAll(string(f.data), from, "fastcgi_pass "+name+";")
		if i == 0 {
			config = upstream + config
		}
		if err := writeFileAtomic(f.path, []byte(config), f.mode); err != nil {
			return err
		}
	}
	return nil
}

func (p *SiteProvisioner) handoffPHP(ctx context.Context, plan SitePlan, pool, unit string, restart func() error) (err error) {
	if p.nginxTest == nil {
		return errors.New("PHP handoff requires nginx configuration validation")
	}
	tmp, pool, unit := switchPool(plan, pool, unit)
	if !strings.Contains(pool, "listen = "+tmp.PHPFPMSocket+"\n") || !strings.Contains(pool, "pid = "+strings.TrimSuffix(tmp.PHPFPMSocket, ".sock")+".pid\n") || strings.Count(unit, "-y "+tmp.PHPFPMConfig+"\n") != 2 {
		return errors.New("invalid PHP handoff configuration")
	}
	files, err := snapshotFiles([]string{plan.NginxConfig, plan.NginxProtectedConfig})
	if err != nil {
		return err
	}
	ctl := func(ctx context.Context, args ...string) error {
		out, e := p.runner.Run(ctx, "systemctl", args...)
		if e != nil {
			return fmt.Errorf("PHP handoff %s: %w: %s", args[0], e, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if err = writeFileAtomic(tmp.PHPFPMConfig, []byte(pool), 0600); err != nil {
		return err
	}
	defer os.Remove(tmp.PHPFPMConfig)
	if err = writeFileAtomic(tmp.PHPServiceUnit, []byte(unit), 0644); err != nil {
		return err
	}
	started := false
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if started {
			err = errors.Join(err, ctl(cleanup, "stop", tmp.PHPServiceName))
		}
		err = errors.Join(err, os.Remove(tmp.PHPServiceUnit), ctl(cleanup, "daemon-reload"))
	}()
	if err = ctl(ctx, "daemon-reload"); err != nil {
		return err
	}
	started = true
	if err = ctl(ctx, "restart", tmp.PHPServiceName); err != nil {
		return err
	}
	if err = waitForUnixSocket(ctx, tmp.PHPFPMSocket, 5*time.Second); err != nil {
		return err
	}
	if err = func() (e error) {
		defer func() { e = errors.Join(e, restoreSnapshots(files)) }()
		if e = switchVhost(plan, tmp, files); e != nil {
			return e
		}
		return p.drainNginx(ctx)
	}(); err != nil {
		return err
	}
	if err = restart(); err != nil {
		return err
	}
	return p.drainNginx(ctx)
}

// systemctl reload only sends HUP. Wait until every previous worker has
// exited before taking its upstream offline, including in-flight requests.
func nginxWorkers() (map[string]bool, error) {
	pid, err := os.ReadFile("/run/nginx.pid")
	if err != nil {
		return nil, err
	}
	id := strings.TrimSpace(string(pid))
	children, err := os.ReadFile(filepath.Join("/proc", id, "task", id, "children"))
	if err != nil {
		return nil, err
	}
	workers := map[string]bool{}
	for _, child := range strings.Fields(string(children)) {
		cmd, e := os.ReadFile(filepath.Join("/proc", child, "cmdline"))
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			return nil, e
		}
		if strings.HasPrefix(string(cmd), "nginx: worker process") {
			workers[child] = true
		}
	}
	if len(workers) == 0 {
		return nil, errors.New("no nginx workers found")
	}
	return workers, nil
}

func (p *SiteProvisioner) drainNginx(ctx context.Context) error {
	if err := p.nginxTest.TestNginxConfig(ctx); err != nil {
		return err
	}
	old, err := nginxWorkers()
	if err != nil {
		return err
	}
	if err = p.reloader.ReloadService(ctx, "nginx"); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("drain nginx workers: %w", ctx.Err())
		case <-time.After(75 * time.Millisecond):
		}
		workers, e := nginxWorkers()
		if e != nil {
			return e
		}
		drained := true
		for pid := range old {
			if workers[pid] {
				drained = false
				break
			}
		}
		if drained {
			return nil
		}
	}
}
