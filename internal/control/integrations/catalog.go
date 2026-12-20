// Package integrations distributes reviewed, versioned extensions for external hosts.
// A catalog entry cannot load code in the panel or grant an API capability.
package integrations

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"embed"
	"fmt"
	"slices"
)

//go:embed whmcs/nakpanel.php whmcs/README.md monitor/check.py monitor/README.md
var assets embed.FS

type Package struct {
	ID, Name, Version, Description, Requires, Digest string
	archive                                          []byte
}

func (p Package) URL() string     { return "/tools-settings/extensions/" + p.ID + ".zip" }
func (p Package) Archive() []byte { return bytes.Clone(p.archive) }
func (p Package) Size() int       { return len(p.archive) }

var catalog = []Package{
	build(Package{ID: "whmcs", Name: "WHMCS provisioning", Version: "1.1.0", Description: "Review usage, create accounts, change plans, suspend, reactivate and cancel hosting. Cancellation retains data.", Requires: "WHMCS server with PHP cURL and a dedicated provisioning key."}, "nakpanel", "nakpanel.php"),
	build(Package{ID: "monitor", Name: "External HTTPS monitor", Version: "1.1.0", Description: "Keep 1,440 response times and optionally send downtime and recovery alerts by HTTPS webhook.", Requires: "A separate host with Python 3.10 or newer. No API key needed."}, "nakpanel-monitor", "check.py"),
}

func Catalog() []Package { return slices.Clone(catalog) }

func build(p Package, folder, main string) Package {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, f := range []string{"README.md", main} {
		b, err := assets.ReadFile(p.ID + "/" + f)
		if err != nil {
			panic(err)
		}
		file, err := w.CreateHeader(&zip.FileHeader{Name: folder + "/" + f, Method: zip.Store})
		if err != nil {
			panic(err)
		}
		if _, err = file.Write(b); err != nil {
			panic(err)
		}
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	p.archive = buf.Bytes()
	p.Digest = fmt.Sprintf("%x", sha256.Sum256(p.archive))
	return p
}
