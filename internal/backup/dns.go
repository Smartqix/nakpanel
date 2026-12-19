package backup

import (
	"archive/tar"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
)

const signingRoot = "/var/lib/bind/nakpanel"
const challengeRoot = "/etc/nakpanel/dns01"

type dnsRestore struct{ uid, gid int }

func (d *dnsRestore) resolveSigner() error {
	if d.uid > 0 && d.gid > 0 {
		return nil
	}
	u, err := user.Lookup("bind")
	if err != nil {
		return err
	}
	uid, e1 := strconv.Atoi(u.Uid)
	gid, e2 := strconv.Atoi(u.Gid)
	if e1 != nil || e2 != nil || uid <= 0 || gid <= 0 {
		return errors.New("restore requires an installed BIND account")
	}
	d.uid, d.gid = uid, gid
	return nil
}

// DNSSEC key directories belong to the local package account. Never trust
// numeric package IDs from the source host. A nil receiver validates structure
// during readback without requiring BIND on the verification machine.
func (d *dnsRestore) prepare(h *tar.Header) error {
	if !strings.HasPrefix(h.Name, TreePrefix) {
		return nil
	}
	path := filepath.Clean("/" + strings.TrimPrefix(h.Name, TreePrefix))
	isSigner := path == signingRoot || strings.HasPrefix(path, signingRoot+"/")
	if !isSigner && path != challengeRoot && !strings.HasPrefix(path, challengeRoot+"/") {
		return nil
	}
	dir := h.Typeflag == tar.TypeDir
	name := TreePrefix + strings.TrimPrefix(path, "/")
	if dir {
		name += "/"
	}
	invalid := errors.New("unexpected DNS signing or challenge entry in backup")
	if h.Name != name || (!dir && h.Typeflag != tar.TypeReg) || h.Linkname != "" {
		return invalid
	}
	uid, gid, mode := 0, 0, int64(0600)
	if isSigner {
		if d != nil {
			if err := d.resolveSigner(); err != nil {
				return err
			}
			gid = d.gid
		}
		if path == signingRoot {
			if !dir {
				return invalid
			}
			mode = 0750
		} else {
			parts := strings.Split(strings.TrimPrefix(path, signingRoot+"/"), "/")
			id, err := strconv.ParseInt(strings.TrimPrefix(parts[0], "zone-"), 10, 64)
			if err != nil || id <= 0 || parts[0] != "zone-"+strconv.FormatInt(id, 10) || len(parts) > 2 || dir != (len(parts) == 1) {
				return invalid
			}
			if d != nil {
				uid = d.uid
			}
			if dir {
				mode = 0700
			} else if parts[1] == "master" {
				uid, mode = 0, 0644
			}
		}
	} else if path == challengeRoot {
		if !dir {
			return invalid
		}
		mode = 0700
	} else if dir || filepath.Dir(path) != challengeRoot {
		return invalid
	}
	if d != nil {
		h.Uid, h.Gid, h.Mode = uid, gid, mode
	}
	return nil
}

// Check existing components before writing. A link in an existing destination
// could otherwise redirect directory creation, chmod or chown on recovery.
func checkDNSDestination(path string) error {
	if path != signingRoot && !strings.HasPrefix(path, signingRoot+"/") && path != challengeRoot && !strings.HasPrefix(path, challengeRoot+"/") {
		return nil
	}
	for p := path; p != "/"; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return errors.New("cannot restore DNS state through a symbolic link")
		}
	}
	return nil
}
