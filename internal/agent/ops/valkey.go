package ops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/nakroteck/nakpanel/internal/types"
)

func (p *HostingToolkitProvisioner) EnsureValkey(ctx context.Context, req types.EnsureValkeyReq) (types.EnsureValkeyResult, error) {
	if req.SubscriptionID <= 0 || site.ValidateUsername(req.Username) != nil || !sha256HexRE.MatchString(req.ACLHash) {
		return types.EnsureValkeyResult{}, errors.New("valid Valkey subscription identity and ACL hash are required")
	}
	if req.State != "enabled" && req.State != "disabled" && req.State != "suspended" {
		return types.EnsureValkeyResult{}, errors.New("invalid Valkey state")
	}
	if !types.ValidValkeyEvictionPolicy(req.EvictionPolicy) {
		return types.EnsureValkeyResult{}, errors.New("invalid Valkey eviction policy")
	}
	if req.EvictionPolicy == "" {
		req.EvictionPolicy = "allkeys-lru"
	}
	if req.MemoryMB < 16 || req.MemoryMB > math.MaxInt32 || req.MaxClients < 1 || req.MaxClients > 10000 || req.IdleTimeout < 0 || req.IdleTimeout > 86400 || req.CPUPercent < 1 || req.CPUPercent > 1000 || req.ProcessLimit < 8 || req.ProcessLimit > 4096 {
		return types.EnsureValkeyResult{}, errors.New("invalid Valkey resource limits")
	}
	valkeyMutationMu.Lock()
	defer valkeyMutationMu.Unlock()
	account, err := p.lookupUser(req.Username)
	if err != nil {
		return types.EnsureValkeyResult{}, err
	}
	uid, err := valkeyTenantID(account.Uid)
	if err != nil {
		return types.EnsureValkeyResult{}, err
	}
	if _, err := valkeyTenantID(account.Gid); err != nil {
		return types.EnsureValkeyResult{}, err
	}
	base := filepath.Join(p.valkeyConfigRoot, fmt.Sprintf("sub-%d", req.SubscriptionID))
	runtimeDir := filepath.Join(p.valkeyRuntimeRoot, fmt.Sprintf("sub-%d", req.SubscriptionID))
	// Only PID 1 creates and owns the lifecycle of the tenant-writable leaf.
	// Never chown or follow paths supplied by a cache process.
	parent := filepath.Dir(p.valkeyRuntimeRoot)
	for _, dir := range []struct {
		path string
		mode os.FileMode
	}{
		{parent, 0750}, {p.valkeyRuntimeRoot, 0711}, {p.valkeyConfigRoot, 0700}, {base, 0700}, {p.systemdUnitDir, 0755},
	} {
		if err := os.MkdirAll(dir.path, dir.mode); err != nil {
			return types.EnsureValkeyResult{}, err
		}
		if err := validateValkeyManagedDirectory(dir.path, uint32(os.Geteuid())); err != nil {
			return types.EnsureValkeyResult{}, err
		}
	}
	if err := os.Chmod(p.valkeyRuntimeRoot, 0711); err != nil {
		return types.EnsureValkeyResult{}, err
	}
	if err := os.Chmod(base, 0700); err != nil {
		return types.EnsureValkeyResult{}, err
	}
	if err := ensureNoSymlinkComponents(p.valkeyRuntimeRoot, runtimeDir); err != nil {
		return types.EnsureValkeyResult{}, err
	}
	socketPath := filepath.Join(runtimeDir, "valkey.sock")
	aclPath := filepath.Join(base, "users.acl")
	configPath := filepath.Join(base, "valkey.conf")
	unitName := fmt.Sprintf("nakpanel-valkey@%d.service", req.SubscriptionID)
	unitPath := filepath.Join(p.systemdUnitDir, unitName)
	acl := renderValkeyACL(req.ACLHash)
	config := fmt.Sprintf(`port 0
protected-mode yes
unixsocket %s
unixsocketperm 0600
save ""
appendonly no
maxmemory %dmb
maxmemory-policy %s
maxclients %d
timeout %d
`, socketPath, req.MemoryMB, req.EvictionPolicy, req.MaxClients, req.IdleTimeout)
	unit := renderValkeyUnit(req, account.Uid, account.Gid)
	paths := []string{aclPath, configPath, unitPath}
	for _, path := range paths {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return types.EnsureValkeyResult{}, err
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0022 != 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) || info.Size() > 65536 {
			return types.EnsureValkeyResult{}, fmt.Errorf("unsafe Valkey configuration file %s", path)
		}
	}
	snapshots, err := snapshotFiles(paths)
	if err != nil {
		return types.EnsureValkeyResult{}, err
	}
	desired := map[string][]byte{aclPath: []byte(acl), configPath: []byte(config), unitPath: []byte(unit)}
	modes := map[string]os.FileMode{aclPath: 0600, configPath: 0600, unitPath: 0644}
	configChanged := false
	hadUnit := false
	for _, snap := range snapshots {
		if snap.path == unitPath {
			hadUnit = snap.exists
		}
		if !snap.exists || !bytes.Equal(snap.data, desired[snap.path]) || snap.mode.Perm() != modes[snap.path] {
			configChanged = true
		}
	}
	wasEnabled := false
	wasActive := false
	if hadUnit {
		wasEnabled, wasActive, err = p.valkeyUnitState(ctx, unitName)
		if err != nil {
			return types.EnsureValkeyResult{}, err
		}
	}
	if output, err := p.runner.Run(ctx, "setfacl", "-m", "u:"+account.Uid+":--x", parent); err != nil {
		return types.EnsureValkeyResult{}, fmt.Errorf("grant subscription cache traversal: %w: %s", err, strings.TrimSpace(string(output)))
	}
	rollback := func(cause error) (types.EnsureValkeyResult, error) {
		var rollbackErrors []error
		if !hadUnit {
			// Remove the enablement link while the unit still exists.
			if _, err := os.Lstat(unitPath); err == nil {
				if _, err := p.runner.Run(context.Background(), "systemctl", "disable", "--now", unitName); err != nil {
					rollbackErrors = append(rollbackErrors, err)
				}
			}
		}
		if restoreErr := restoreSnapshots(snapshots); restoreErr != nil {
			rollbackErrors = append(rollbackErrors, restoreErr)
		}
		if _, reloadErr := p.runner.Run(context.Background(), "systemctl", "daemon-reload"); reloadErr != nil {
			rollbackErrors = append(rollbackErrors, reloadErr)
		}
		if hadUnit {
			enableAction := "disable"
			if wasEnabled {
				enableAction = "enable"
			}
			if _, serviceErr := p.runner.Run(context.Background(), "systemctl", enableAction, unitName); serviceErr != nil {
				rollbackErrors = append(rollbackErrors, serviceErr)
			}
			action := "stop"
			if wasActive {
				action = "restart"
			}
			if _, serviceErr := p.runner.Run(context.Background(), "systemctl", action, unitName); serviceErr != nil {
				rollbackErrors = append(rollbackErrors, serviceErr)
			}
		}
		return types.EnsureValkeyResult{}, errors.Join(append([]error{cause}, rollbackErrors...)...)
	}
	if configChanged {
		for _, snap := range snapshots {
			if err := writeFileAtomic(snap.path, desired[snap.path], modes[snap.path]); err != nil {
				return rollback(err)
			}
		}
		if output, err := p.runner.Run(ctx, "systemctl", "daemon-reload"); err != nil {
			return rollback(fmt.Errorf("reload Valkey unit: %w: %s", err, strings.TrimSpace(string(output))))
		}
	}
	running := req.State == "enabled"
	restarted := false
	if !running {
		if wasEnabled || wasActive {
			if output, err := p.runner.Run(ctx, "systemctl", "disable", "--now", unitName); err != nil {
				return rollback(fmt.Errorf("stop Valkey service: %w: %s", err, strings.TrimSpace(string(output))))
			}
		}
	} else {
		if !wasEnabled {
			if output, err := p.runner.Run(ctx, "systemctl", "enable", unitName); err != nil {
				return rollback(fmt.Errorf("enable Valkey service: %w: %s", err, strings.TrimSpace(string(output))))
			}
		}
		ready := wasActive && valkeySocketReady(socketPath, uid)
		if req.Flush || configChanged || !ready {
			if output, err := p.runner.Run(ctx, "systemctl", "restart", unitName); err != nil {
				return rollback(fmt.Errorf("restart Valkey service: %w: %s", err, strings.TrimSpace(string(output))))
			}
			restarted = true
			if err := p.waitForValkeyReady(ctx, unitName, socketPath, uid); err != nil {
				return rollback(err)
			}
		}
	}
	return types.EnsureValkeyResult{
		SocketPath: socketPath,
		Changed:    configChanged || restarted || wasEnabled != running || wasActive != running,
		Running:    running,
		Flushed:    restarted,
	}, nil
}

func (p *HostingToolkitProvisioner) valkeyUnitState(ctx context.Context, unitName string) (bool, bool, error) {
	enabledOutput, enabledErr := p.runner.Run(ctx, "systemctl", "is-enabled", unitName)
	enabledState := strings.TrimSpace(string(enabledOutput))
	if enabledState != "enabled" && enabledState != "disabled" {
		return false, false, fmt.Errorf("inspect Valkey enabled state: %w: %s", enabledErr, enabledState)
	}
	activeOutput, activeErr := p.runner.Run(ctx, "systemctl", "is-active", unitName)
	activeState := strings.TrimSpace(string(activeOutput))
	// systemctl reports a failed unit with exit status 3. That is observed
	// service state, not an inspection failure: reconciliation must be able to
	// rewrite its configuration and restart it. Unknown/malformed responses
	// still fail closed.
	if activeState != "active" && activeState != "inactive" && activeState != "failed" {
		return false, false, fmt.Errorf("inspect Valkey active state: %w: %s", activeErr, activeState)
	}
	return enabledState == "enabled", activeState == "active", nil
}

const valkeyExec = "/usr/bin/valkey-server %d/valkey.conf --aclfile %d/users.acl"

func renderValkeyUnit(req types.EnsureValkeyReq, uid, gid string) string {
	// The memory ceiling includes allocator and client overhead beyond maxmemory.
	memoryMB := max(req.MemoryMB+32, req.MemoryMB+req.MemoryMB/4)
	return fmt.Sprintf(`[Unit]
Description=Nakpanel cache for subscription %[1]d
Wants=nakpanel-agent.service
After=nakpanel-agent.service

[Service]
Type=exec
User=%[2]s
Group=%[3]s
UMask=0077
RuntimeDirectory=nakpanel/valkey/sub-%[1]d
RuntimeDirectoryMode=0700
LoadCredential=valkey.conf:/etc/nakpanel/valkey/sub-%[1]d/valkey.conf
LoadCredential=users.acl:/etc/nakpanel/valkey/sub-%[1]d/users.acl
ExecStart=%[4]s
Restart=on-failure
RestartSec=2s
NoNewPrivileges=yes
CapabilityBoundingSet=
PrivateNetwork=yes
RestrictAddressFamilies=AF_UNIX
PrivateTmp=yes
PrivateDevices=yes
ProtectSystem=strict
ProtectHome=yes
ProtectKernelTunables=yes
ProtectKernelModules=yes
ProtectControlGroups=yes
RestrictNamespaces=yes
RestrictSUIDSGID=yes
LockPersonality=yes
MemoryMax=%[5]dM
CPUQuota=%[6]d%%
TasksMax=%[7]d

[Install]
WantedBy=multi-user.target
`, req.SubscriptionID, uid, gid, valkeyExec, memoryMB, req.CPUPercent, req.ProcessLimit)
}

func renderValkeyACL(hash string) string {
	return fmt.Sprintf("user default off\nuser app on #%s ~* &* +@read +@write +ping -flushall -flushdb -config -acl -module -debug -monitor -shutdown -save -bgsave -replicaof -slaveof\n", hash)
}

func valkeySocketReady(socketPath string, uid uint32) bool {
	dir, err := os.Lstat(filepath.Dir(socketPath))
	if err != nil || !dir.IsDir() || dir.Mode().Perm() != 0700 {
		return false
	}
	info, err := os.Lstat(socketPath)
	if err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0600 {
		return false
	}
	dirStat := dir.Sys().(*syscall.Stat_t)
	socketStat := info.Sys().(*syscall.Stat_t)
	return dirStat.Uid == socketStat.Uid && (uid == 0 || socketStat.Uid == uid)
}

func (p *HostingToolkitProvisioner) waitForValkeyReady(ctx context.Context, unitName, socketPath string, uid uint32) error {
	timer := time.NewTimer(15 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	var lastStatus string
	for {
		output, activeErr := p.runner.Run(ctx, "systemctl", "is-active", unitName)
		lastStatus = strings.TrimSpace(string(output))
		if activeErr == nil && lastStatus == "active" && valkeySocketReady(socketPath, uid) {
			return nil
		}
		if lastStatus == "failed" {
			return fmt.Errorf("Valkey service failed before its Unix socket became ready")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return fmt.Errorf("Valkey service did not become ready (status %q)", lastStatus)
		case <-ticker.C:
		}
	}
}

func (p *HostingToolkitProvisioner) ValkeyStatus(ctx context.Context, subscriptionID int64) (types.ValkeyStatus, error) {
	if subscriptionID <= 0 {
		return types.ValkeyStatus{}, errors.New("subscription id is required")
	}
	socket := filepath.Join(p.valkeyRuntimeRoot, fmt.Sprintf("sub-%d", subscriptionID), "valkey.sock")
	output, err := p.runner.Run(ctx, "systemctl", "is-active", fmt.Sprintf("nakpanel-valkey@%d.service", subscriptionID))
	status := types.ValkeyStatus{Running: err == nil && strings.TrimSpace(string(output)) == "active" && valkeySocketReady(socket, 0), SocketPath: socket}
	if !status.Running && err == nil {
		status.LastError = "private Valkey socket is unavailable"
	} else if err != nil {
		status.LastError = strings.TrimSpace(string(output))
	}
	return status, nil
}
