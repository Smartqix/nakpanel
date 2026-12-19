package ops

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"strconv"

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
