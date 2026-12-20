package ops

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/nakroteck/nakpanel/internal/types"
)

const bindSigningRoot = "/var/lib/bind/nakpanel"

func dnsMasterPath(req types.ConfigureDNSZoneReq) string {
	if req.DNSSEC {
		return filepath.Join(bindSigningRoot, fmt.Sprintf("zone-%d", req.ZoneID), "master")
	}
	return filepath.Join(req.ZoneDir, "db."+req.Domain)
}

// BIND writes keys, signed copies and journals alongside the input. Keep
// these outside /etc, separate from other zones and inaccessible to tenants.
func prepareDNSKeys(zoneID int64) error {
	u, err := user.Lookup("bind")
	if err != nil {
		return err
	}
	uid, e1 := strconv.Atoi(u.Uid)
	gid, e2 := strconv.Atoi(u.Gid)
	if e1 != nil || e2 != nil || uid <= 0 || gid <= 0 || zoneID <= 0 {
		return errors.New("invalid DNS signer identity")
	}
	for _, d := range []struct {
		path string
		uid  int
		mode os.FileMode
	}{
		{bindSigningRoot, 0, 0750}, {filepath.Join(bindSigningRoot, fmt.Sprintf("zone-%d", zoneID)), uid, 0700},
	} {
		if err := os.Mkdir(d.path, d.mode); err != nil && !os.IsExist(err) {
			return err
		}
		info, err := os.Lstat(d.path)
		if err != nil || !info.IsDir() {
			return errors.New("invalid DNS signing directory")
		}
		dir, err := os.Open(d.path)
		if err != nil {
			return err
		}
		defer dir.Close()
		actual, err := dir.Stat()
		if err != nil || !os.SameFile(info, actual) {
			return errors.New("DNS signing directory changed")
		}
		if err = dir.Chown(d.uid, gid); err != nil {
			return err
		}
		if err = dir.Chmod(d.mode); err != nil {
			return err
		}
	}
	return nil
}

// BIND can load the last signed snapshot unchanged when an unsigned zone
// returns to inline signing. The old serial can even precede the secondary's
// current serial. Discard only derived, inactive files. Keep keys and state.
func resetInactiveSigner(master, include string) error {
	config, err := os.ReadFile(include)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if strings.Contains(string(config), "inline-signing yes;") {
		return nil
	}
	for _, suffix := range []string{".signed", ".signed.jnl", ".signed.jbk", ".jnl", ".jbk"} {
		name := master + suffix
		info, err := os.Lstat(name)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("invalid DNS signing cache file")
		}
		if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}
