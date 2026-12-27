package ops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/nakroteck/nakpanel/internal/nativeapp"
	"github.com/nakroteck/nakpanel/internal/types"
)

const nativeRoot = nativeapp.Root
const nativeFlag = nativeapp.EnableMarker
const nativeUnits = "/etc/systemd/system"

type nativeRelease = nativeapp.Release
type nativeState nativeapp.State

func nativeStatePath(id int64) string { return fmt.Sprintf("%s/site-%d.json", nativeRoot, id) }
func (s nativeState) base() string {
	return fmt.Sprintf("%s/releases/%d/%d", nativeRoot, s.Owner.SubscriptionID, s.SiteID)
}
func (s nativeState) unit(id int64) string {
	return fmt.Sprintf("nakpanel-native-%d-%d-%d", s.Owner.SubscriptionID, s.SiteID, id)
}
func (s nativeState) socket() string { return "/run/nakpanel-native/" + s.unit(s.Current.ID) + ".sock" }

func nativeEnabled() bool {
	info, err := os.Lstat(nativeFlag)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm() == 0600 && siteIdentityOwnedByAgent(info)
}
func nativePlatform() error {
	data, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return err
	}
	lines := "\n" + string(data) + "\n"
	if os.Geteuid() != 0 || !strings.Contains(lines, "\nID=ubuntu\n") || !strings.Contains(lines, "\nVERSION_ID=\"26.04\"\n") || !strings.Contains(lines, "\nVERSION_CODENAME=resolute\n") {
		return errors.New("native hosting requires Ubuntu 26.04")
	}
	return nil
}

// Only traverse root-owned anchors. A directory writable by a tenant must
// never be used for systemd units, release publication or cleanup.
func nativeDirs(path string, create bool) error {
	current := "/"
	for _, part := range strings.Split(strings.TrimPrefix(filepath.Clean(path), "/"), "/") {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) && create {
			if err = os.Mkdir(current, 0711); err != nil {
				return err
			}
			info, err = os.Lstat(current)
		}
		if err != nil {
			return err
		}
		if !info.IsDir() || !siteIdentityOwnedByAgent(info) || info.Mode().Perm()&0022 != 0 {
			return errors.New("unsafe native application directory")
		}
	}
	return nil
}

func nativeFile(path string, maxBytes int64, gid int) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || !siteIdentityOwnedByAgent(info) || int(st.Gid) != gid || st.Nlink != 1 || info.Mode().Perm()&0027 != 0 || info.Size() > maxBytes {
		return errors.New("unsafe native application file")
	}
	return nil
}

func readNative(id int64, username, domain string) (nativeState, error) {
	var s nativeState
	if id <= 0 {
		return s, nil
	}
	if _, err := os.Lstat(nativeRoot); errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err := nativeDirs(nativeRoot, false); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return s, err
	}
	path := nativeStatePath(id)
	if err := nativeFile(path, 8192, 0); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return s, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return s, err
	}
	if err = json.Unmarshal(data, &s); err != nil {
		return s, err
	}
	if s.SiteID != id || s.Owner.SubscriptionID <= 0 || s.Domain != domain || s.Owner.Username != username || s.Revision <= 0 || s.Current.ID <= 0 || s.Previous.ID < 0 {
		return nativeState{}, nativeapp.ErrScope
	}
	return s, nil
}

func (s nativeState) save() error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeFileAtomic(nativeStatePath(s.SiteID), data, 0600)
}

func nativeOwner(a types.EnsureSubscriptionAccountReq) (nativeapp.Identity, error) {
	var id nativeapp.Identity
	u, err := user.Lookup(a.Username)
	if err != nil {
		return id, err
	}
	uid, err := strconv.Atoi(u.Uid)
	if err != nil {
		return id, err
	}
	gid, err := strconv.Atoi(u.Gid)
	if err != nil {
		return id, err
	}
	g, err := user.LookupGroupId(u.Gid)
	if err != nil || g.Name != a.Username || u.HomeDir != a.HomePath || u.Username != a.Username {
		return id, nativeapp.ErrScope
	}
	groups, err := u.GroupIds()
	if err != nil {
		return id, err
	}
	for _, group := range groups {
		if group != u.Gid {
			return id, errors.New("unexpected tenant supplementary group")
		}
	}
	manager := NewLinuxUserManager(LinuxUserManagerOptions{})
	if err = manager.verifyMarker(a.Username, uid, a.HomePath); err != nil {
		return id, err
	}
	if err = nativeDirs(filepath.Dir(a.Domains[0].DocumentRoot), false); err != nil {
		return id, err
	}
	return nativeapp.Identity{SubscriptionID: a.SubscriptionID, Username: a.Username, UID: uid, GID: gid}, nil
}

func nativeSystemctl(ctx context.Context, runner CommandRunner, args ...string) error {
	output, err := runner.Run(ctx, "systemctl", args...)
	if err != nil {
		return fmt.Errorf("native unit %s: %w: %.400s", args[0], err, output)
	}
	return nil
}

func (s nativeState) retireUnits(ctx context.Context, runner CommandRunner, id int64, socket, service bool) error {
	unit := s.unit(id)
	var retired []string
	if socket {
		if err := nativeSystemctl(ctx, runner, "disable", "--now", unit+".socket"); err != nil {
			return err
		}
		retired = append(retired, unit+".socket")
	}
	if service {
		if err := nativeSystemctl(ctx, runner, "stop", unit+".service"); err != nil {
			return err
		}
		retired = append(retired, unit+".service")
	}
	// A rejected release can leave failed units visible after daemon-reload.
	// Clear just this release. Already unloaded units need no further cleanup.
	if len(retired) > 0 {
		_ = nativeSystemctl(ctx, runner, append([]string{"reset-failed"}, retired...)...)
	}
	return nil
}

// Enumerate the exact site tree as well as the selected release. A process
// interruption can leave a candidate on disk before its health check commits.
func (s nativeState) prune(ctx context.Context, runner CommandRunner, keep nativeState) error {
	if err := nativeDirs(s.base(), false); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	entries, err := os.ReadDir(s.base())
	if err != nil {
		return err
	}
	removed := false
	for _, entry := range entries {
		id, err := strconv.ParseInt(entry.Name(), 10, 64)
		if err != nil || id <= 0 || strconv.FormatInt(id, 10) != entry.Name() || !entry.IsDir() {
			return errors.New("unexpected native release entry")
		}
		if keep.Running && keep.Current.ID == id {
			continue
		}
		unit := s.unit(id)
		socket := filepath.Join(nativeUnits, unit+".socket")
		service := filepath.Join(nativeUnits, unit+".service")
		_, socketErr := os.Lstat(socket)
		_, serviceErr := os.Lstat(service)
		if socketErr != nil && !errors.Is(socketErr, os.ErrNotExist) {
			return socketErr
		}
		if serviceErr != nil && !errors.Is(serviceErr, os.ErrNotExist) {
			return serviceErr
		}
		if err = s.retireUnits(ctx, runner, id, socketErr == nil, serviceErr == nil); err != nil {
			return err
		}
		for _, path := range []string{socket, service} {
			if err = os.Remove(path); err == nil {
				removed = true
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		if keep.Current.ID != id && keep.Previous.ID != id {
			if err = os.RemoveAll(filepath.Join(s.base(), entry.Name())); err != nil {
				return err
			}
		}
	}
	if removed {
		return nativeSystemctl(ctx, runner, "daemon-reload")
	}
	return nil
}

func disableNative(ctx context.Context, runner CommandRunner, id, subscriptionID int64, username, domain string, remove bool) error {
	state, err := readNative(id, username, domain)
	if err != nil {
		return err
	}
	if state.SiteID == 0 {
		if subscriptionID <= 0 {
			return nil
		}
		state = nativeState{SiteID: id, Owner: nativeapp.Identity{SubscriptionID: subscriptionID}}
	} else if subscriptionID > 0 && state.Owner.SubscriptionID != subscriptionID {
		return nativeapp.ErrScope
	}
	if _, err = os.Lstat(state.base()); errors.Is(err, os.ErrNotExist) && state.Current.ID == 0 {
		return nil
	}
	if err = nativePlatform(); err != nil {
		return err
	}
	keep := state
	keep.Running = false
	if remove {
		keep = nativeState{}
	}
	if err = state.prune(ctx, runner, keep); err != nil {
		return err
	}
	if remove {
		if err = os.Remove(nativeStatePath(id)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err = os.Remove(state.base()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	} else if state.Running || state.RecoveryPending {
		keep.RecoveryPending = false
		keep.Revision = time.Now().UnixMicro()
		return keep.save()
	}
	return nil
}

// Suspension and policy revocation must also stop socket activation. Never
// silently restart application code when an account is later reactivated.
func (p *SubscriptionAccountProvisioner) checkNativePolicy(ctx context.Context, a types.EnsureSubscriptionAccountReq, d types.SubscriptionDomain) error {
	if p.homeRoot != "/home" || d.SiteID <= 0 {
		return nil
	}
	siteConfigMutationMu.Lock()
	defer siteConfigMutationMu.Unlock()
	state, err := readNative(d.SiteID, a.Username, d.Domain)
	if err != nil {
		return err
	}
	if state.SiteID == 0 || !state.Running {
		return nil
	}
	if state.Owner.SubscriptionID != a.SubscriptionID {
		return nativeapp.ErrScope
	}
	a.Domains = []types.SubscriptionDomain{d}
	plan, planErr := state.plan(a)
	if nativeEnabled() && planErr == nil {
		owner, identityErr := nativeOwner(a)
		_, expected, unitErr := plan.Units()
		installed, readErr := os.ReadFile(filepath.Join(nativeUnits, plan.UnitName()+".service"))
		if identityErr == nil && owner == state.Owner && unitErr == nil && readErr == nil && string(installed) == expected {
			return nil
		}
	}
	return disableNative(ctx, p.runner, d.SiteID, a.SubscriptionID, a.Username, d.Domain, false)
}
