package backup

import (
	"archive/tar"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/nakroteck/nakpanel/internal/nativeapp"
)

// ArchiveCoverage verifies promised data during existing readback and restore
// passes. This is an inventory check, not a database restore rehearsal.
type ArchiveCoverage struct {
	hostingPG                 pgExtract
	native                    map[string]int
	nativeStates              []nativeapp.State
	nativePackages            map[string]*nativePackage
	mailCurrent, mailManifest bool
	databases                 map[string]bool
}

func (c *ArchiveCoverage) Observe(h *tar.Header) {
	if !h.FileInfo().Mode().IsRegular() || h.Size == 0 {
		return
	}
	if strings.HasPrefix(h.Name, TreePrefix+"var/lib/stalwart/data/") {
		name := filepath.Base(h.Name)
		c.mailCurrent = c.mailCurrent || name == "CURRENT"
		c.mailManifest = c.mailManifest || strings.HasPrefix(name, "MANIFEST-")
	}
	if strings.HasPrefix(h.Name, MariaDBPrefix) && strings.HasSuffix(h.Name, ".sql.gz") {
		if c.databases == nil {
			c.databases = make(map[string]bool)
		}
		c.databases[strings.TrimSuffix(strings.TrimPrefix(h.Name, MariaDBPrefix), ".sql.gz")] = true
	}
}
func (c ArchiveCoverage) Validate(m Manifest) error {
	if err := c.hostingPG.complete(m.HostingPG); err != nil {
		return err
	}
	if m.IncludeMailData && !(c.mailCurrent && c.mailManifest) {
		return errors.New("backup: requested Stalwart RocksDB data is incomplete")
	}
	for _, db := range m.TenantDatabases {
		if !c.databases[db] {
			return fmt.Errorf("backup: missing tenant database dump for %s", db)
		}
	}
	return c.validateNative(m)
}

func CheckMailStore(root string) error {
	var coverage ArchiveCoverage
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Name() != "CURRENT" && !strings.HasPrefix(entry.Name(), "MANIFEST-") {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			coverage.Observe(&tar.Header{Name: TreePrefix + "var/lib/stalwart/data/" + entry.Name(), Size: info.Size(), Typeflag: tar.TypeReg})
		}
		if coverage.mailCurrent && coverage.mailManifest {
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return err
	}
	return coverage.Validate(Manifest{IncludeMailData: true})
}
