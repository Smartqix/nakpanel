package ops

import (
	"context"
	"net"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/types"
)

func TestValkeyReconcilePreservesWarmCacheAndRotatesACL(t *testing.T) {
	// Unix socket addresses must fit in sockaddr_un on macOS and Linux.
	root, err := os.MkdirTemp("/tmp", "np-cache-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	const unit = "nakpanel-valkey@12.service"
	runner := &teardownRunner{outputs: map[string][]byte{"systemctl is-enabled " + unit: []byte("enabled"), "systemctl is-active " + unit: []byte("active")}}
	p := NewHostingToolkitProvisioner(HostingToolkitOptions{
		SystemdUnitDir: filepath.Join(root, "units"), ValkeyConfigRoot: filepath.Join(root, "config"),
		ValkeyRuntimeRoot: filepath.Join(root, "run", "valkey"), Runner: runner})
	uid := max(os.Geteuid(), 1)
	p.lookupUser = func(name string) (*user.User, error) {
		return &user.User{Username: name, Uid: strconv.Itoa(uid), Gid: "1012"}, nil
	}
	req := types.EnsureValkeyReq{SubscriptionID: 12, Username: "nptenant", State: "disabled", ACLHash: strings.Repeat("a", 64), MemoryMB: 64, MaxClients: 32, CPUPercent: 25, ProcessLimit: 64, IdleTimeout: 300}
	ctx := context.Background()
	req.EvictionPolicy = "allkeys-lru\nport 6379"
	if _, err := p.EnsureValkey(ctx, req); err == nil {
		t.Fatal("accepted invalid eviction policy")
	}
	req.EvictionPolicy = "allkeys-lfu"
	result, err := p.EnsureValkey(ctx, req)
	if err != nil || result.Running || !result.Changed {
		t.Fatalf("prepare disabled cache: %+v, %v", result, err)
	}
	base := filepath.Join(p.valkeyConfigRoot, "sub-12")
	acl := filepath.Join(base, "users.acl")
	config := filepath.Join(base, "valkey.conf")
	for _, path := range []string{acl, config} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("unsafe credential: %v %v", info, err)
		}
	}
	data, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"port 0", "unixsocket " + result.SocketPath, "unixsocketperm 0600", `save ""`, "appendonly no", "maxmemory 64mb", "maxmemory-policy allkeys-lfu", "maxclients 32", "timeout 300"} {
		if !strings.Contains(string(data), line+"\n") {
			t.Fatalf("config lacks %q: %s", line, data)
		}
	}
	// Simulate the private leaf created by systemd and its active service.
	dir := filepath.Dir(result.SocketPath)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	socket, err := net.Listen("unix", result.SocketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()
	if err := os.Chmod(result.SocketPath, 0600); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		for _, path := range []string{dir, result.SocketPath} {
			if err := os.Chown(path, uid, -1); err != nil {
				t.Fatal(err)
			}
		}
	}
	runner.calls = nil
	req.State = "enabled"
	result, err = p.EnsureValkey(ctx, req)
	if err != nil || !result.Running || result.Changed || result.Flushed || runner.saw("systemctl", "restart", unit) || runner.saw("systemctl", "daemon-reload") {
		t.Fatalf("warm cache restarted: %+v, %v, %v", result, err, runner.calls)
	}
	req.ACLHash = strings.Repeat("b", 64)
	result, err = p.EnsureValkey(ctx, req)
	if err != nil || !result.Running || !result.Flushed || !result.Changed || !runner.saw("systemctl", "restart", unit) {
		t.Fatalf("rotation: %+v, %v, %v", result, err, runner.calls)
	}
	data, err = os.ReadFile(acl)
	if err != nil || string(data) != renderValkeyACL(req.ACLHash) {
		t.Fatal("new ACL was not persisted")
	}
	if err := os.Chmod(result.SocketPath, 0666); err != nil {
		t.Fatal(err)
	}
	if status, err := p.ValkeyStatus(ctx, req.SubscriptionID); err != nil || status.Running || status.LastError == "" {
		t.Fatalf("unsafe socket reported healthy: %+v %v", status, err)
	}
}
