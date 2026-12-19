package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"

	"github.com/nakroteck/nakpanel/internal/nativeapp"
	"github.com/nakroteck/nakpanel/internal/site"
)

const nativeUnitDir = "/etc/systemd/system/"
const socketWants = nativeUnitDir + "sockets.target.wants/"

var nativeStatePath = regexp.MustCompile("^" + nativeapp.Root + "/site-[1-9][0-9]*[.]json$")
var nativeSourcePath = regexp.MustCompile("^" + nativeapp.Root + "/releases/([1-9][0-9]*/){3}(.+)$")
var nativeProxy = regexp.MustCompile("proxy_pass http://unix:/run/nakpanel-native/(nakpanel-native-[0-9]+-[0-9]+-[0-9]+)[.]sock:;")

type nativePackage struct {
	gid       int
	inventory nativeapp.Inventory
}

func nativeUnitPath(path string) bool {
	return strings.HasPrefix(path, nativeUnitDir) && strings.HasPrefix(filepath.Base(path), "nakpanel-native-")
}

func nativeTargetOnly(path string) bool {
	return path == nativeapp.EnableMarker || nativeUnitPath(path)
}

func readNativeState(path string, h *tar.Header, r io.Reader) (nativeapp.State, error) {
	var s nativeapp.State
	if h.Typeflag != tar.TypeReg || h.Uid != 0 || h.Gid != 0 || h.Mode != 0600 || h.Size > 8192 {
		return s, errors.New("unsafe native selection")
	}
	data, err := io.ReadAll(io.LimitReader(r, 8193))
	if err != nil {
		return s, err
	}
	if json.Unmarshal(data, &s) != nil || len(data) > 8192 || path != fmt.Sprintf("%s/site-%d.json", nativeapp.Root, s.SiteID) ||
		s.SiteID <= 0 || s.Owner.SubscriptionID <= 0 || s.Owner.UID < site.TenantSystemIDMin || s.Owner.UID > site.TenantSystemIDMax ||
		s.Owner.GID < site.TenantSystemIDMin || s.Owner.GID > site.TenantSystemIDMax || site.ValidateDomain(s.Domain) != nil || site.ValidateUsername(s.Owner.Username) != nil ||
		s.Current.ID <= 0 || s.Previous.ID < 0 || s.Current.ID == s.Previous.ID || s.Revision < max(s.Current.ID, s.Previous.ID) {
		return s, errors.New("invalid native selection")
	}
	return s, nil
}

// Read back both retained generations, including numeric ownership. Never trust
// a socket enablement link to name a different application or unit.
func (c *ArchiveCoverage) ObserveNative(h *tar.Header, r io.Reader) error {
	if !strings.HasPrefix(h.Name, TreePrefix) {
		return nil
	}
	path := filepath.Clean("/" + strings.TrimPrefix(h.Name, TreePrefix))
	if !nativeUnitPath(path) && path != nativeapp.Root && !strings.HasPrefix(path, nativeapp.Root+"/") {
		return nil
	}
	if c.native == nil {
		c.native = make(map[string]int)
	}
	if _, dup := c.native[path]; dup || h.Uid != 0 {
		return fmt.Errorf("unsafe or duplicate native entry %s", path)
	}
	c.native[path] = h.Gid
	switch {
	case strings.HasPrefix(path, socketWants):
		target := h.Linkname
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path), target)
		}
		if h.Typeflag != tar.TypeSymlink || target != nativeUnitDir+filepath.Base(path) || !strings.HasSuffix(path, ".socket") {
			return errors.New("unsafe native socket enablement")
		}
	case nativeUnitPath(path):
		if filepath.Dir(path) != "/etc/systemd/system" || h.Typeflag != tar.TypeReg || h.Size <= 0 || h.Mode&0022 != 0 {
			return errors.New("unsafe native unit")
		}
	case h.Typeflag == tar.TypeDir:
		if h.Mode&0022 != 0 {
			return errors.New("unsafe native directory")
		}
	case nativeStatePath.MatchString(path):
		s, err := readNativeState(path, h, r)
		if err != nil {
			return err
		}
		c.nativeStates = append(c.nativeStates, s)
	case nativeSourcePath.MatchString(path):
		if h.Typeflag != tar.TypeReg || h.Mode != 0640 || h.Size < 0 || h.Size > nativeapp.MaxPackageFileBytes || h.Name != TreePrefix+strings.TrimPrefix(path, "/") {
			return errors.New("unsafe native source")
		}
		name := nativeSourcePath.FindStringSubmatch(path)[2]
		dir := strings.TrimSuffix(path, "/"+name)
		if c.nativePackages == nil {
			c.nativePackages = make(map[string]*nativePackage)
		}
		pkg := c.nativePackages[dir]
		if pkg == nil {
			pkg = &nativePackage{gid: h.Gid}
			c.nativePackages[dir] = pkg
		}
		data, err := io.ReadAll(io.LimitReader(r, h.Size+1))
		if err != nil || int64(len(data)) != h.Size || h.Gid != pkg.gid {
			return errors.New("invalid native package")
		}
		return pkg.inventory.Add(name, data)
	default:
		return fmt.Errorf("unexpected native entry %s", path)
	}
	return nil
}

func (c ArchiveCoverage) validateNative(m Manifest) error {
	listed := make(map[string]bool)
	for _, p := range m.SystemdUnits {
		if nativeUnitPath(p) {
			if _, ok := c.native[p]; !ok {
				return fmt.Errorf("missing native unit %s", p)
			}
			listed[p] = true
		}
	}
	for _, s := range c.nativeStates {
		for _, release := range []nativeapp.Release{s.Current, s.Previous} {
			if release.ID == 0 {
				continue
			}
			name := nativeapp.EntryPoint(release.Runtime)
			if name == "" {
				return errors.New("unknown native runtime")
			}
			path := fmt.Sprintf("%s/releases/%d/%d/%d/%s", nativeapp.Root, s.Owner.SubscriptionID, s.SiteID, release.ID, name)
			pkg := c.nativePackages[filepath.Dir(path)]
			if c.native[path] != s.Owner.GID || pkg == nil || !pkg.inventory.Match(release) {
				return fmt.Errorf("missing or mismatched native source for site %d", s.SiteID)
			}
		}
		if s.Running {
			unit := s.UnitName()
			if !listed[nativeUnitDir+unit+".socket"] || !listed[nativeUnitDir+unit+".service"] || !listed[socketWants+unit+".socket"] {
				return fmt.Errorf("missing native activation inventory for site %d", s.SiteID)
			}
		}
	}
	return nil
}

// Take a target-only inventory before services stop. Opt-in is never derived
// from restored files. The agent checks it again just before activation.
func nativePreflight(m Manifest) func(nativeapp.Runtime) bool {
	var node, python bool
	for _, path := range m.SystemdUnits {
		if nativeUnitPath(path) {
			node, python = nativeReady(nativeapp.Node), nativeReady(nativeapp.Python)
			break
		}
	}
	return func(runtime nativeapp.Runtime) bool {
		return (runtime == nativeapp.Node && node) || (runtime == nativeapp.Python && python)
	}
}

func nativeReady(runtime nativeapp.Runtime) bool {
	trusted := func(info os.FileInfo) bool {
		if info == nil || !info.Mode().IsRegular() {
			return false
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		return ok && st.Uid == 0 && info.Mode().Perm()&0022 == 0
	}
	marker, err := os.Lstat(nativeapp.EnableMarker)
	if err != nil || !trusted(marker) || marker.Mode().Perm() != 0600 {
		return false
	}
	bin := "/usr/bin/node"
	if runtime == nativeapp.Python {
		bin = "/usr/bin/python3"
	} else if runtime != nativeapp.Node {
		return false
	}
	info, err := os.Stat(bin)
	return err == nil && trusted(info) && info.Mode().Perm()&0001 != 0
}

// Stop every restored route before nginx starts. Only the agent can regenerate
// units and reopen a route, after the control plane checks the restored intent.
func prepareNativeEntry(h *tar.Header, r io.Reader, ready func(nativeapp.Runtime) bool) (io.Reader, *nativeapp.State, error) {
	path := filepath.Clean("/" + strings.TrimPrefix(h.Name, TreePrefix))
	if nativeStatePath.MatchString(path) {
		s, err := readNativeState(path, h, r)
		if err != nil {
			return nil, nil, err
		}
		s.RecoveryPending = s.Running && ready(s.Current.Runtime)
		s.Running = false
		data, err := json.Marshal(s)
		h.Size = int64(len(data))
		return bytes.NewReader(data), &s, err
	}
	if h.Typeflag == tar.TypeReg && (strings.HasPrefix(path, "/etc/nginx/sites-available/") || strings.HasPrefix(path, "/etc/nginx/sites-enabled/")) && h.Size <= 1<<20 {
		data, err := io.ReadAll(r)
		if err != nil {
			return nil, nil, err
		}
		data = nativeProxy.ReplaceAll(data, []byte(nativeapp.HeldRoute("$1")+"\n"))
		if bytes.Contains(data, []byte("/run/nakpanel-native/")) {
			return nil, nil, errors.New("unrecognized native route")
		}
		h.Size = int64(len(data))
		return bytes.NewReader(data), nil, nil
	}
	return r, nil, nil
}

func stopTargetNative(ctx context.Context, unit string) error {
	args := []string{"stop", unit}
	if strings.HasSuffix(unit, ".socket") {
		args = []string{"disable", "--now", unit}
	}
	if err := runQuiet(ctx, "systemctl", args...); err != nil {
		return err
	}
	return os.Remove(nativeUnitDir + unit)
}

func quarantineNativeTarget(opts RestoreOptions) error {
	info, err := os.Lstat(nativeapp.Root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return errors.New("unsafe native restore target")
	}
	dir, err := os.MkdirTemp(filepath.Dir(nativeapp.Root), ".native-before-restore-")
	if err != nil {
		return err
	}
	if err = os.Rename(nativeapp.Root, filepath.Join(dir, "native")); err != nil {
		return err
	}
	opts.log("warning: previous native applications set aside in %s", dir)
	return nil
}
