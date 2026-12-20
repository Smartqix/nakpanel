package nativeapp

import (
	"archive/zip"
	"bytes"
	"sort"

	"github.com/nakroteck/nakpanel/internal/types"
)

// PreparePackage merges only prebuilt dependency trees. Never run scripts,
// fetch registries, install wheels or trust the original archive metadata.
func PreparePackage(runtime Runtime, application, dependencies []byte) ([]byte, error) {
	if len(application)+len(dependencies) > types.MaxNativeArchive {
		return nil, ErrPackage
	}
	files, err := Unpack(runtime, application)
	if err != nil {
		return nil, err
	}
	prefix := "node_modules"
	if runtime == Python {
		prefix = "vendor"
	}
	extra, err := unpackFiles(dependencies, prefix)
	if err != nil || len(extra) == 0 || len(files)+len(extra) > MaxPackageFiles {
		return nil, ErrPackage
	}
	for name, data := range extra {
		if _, exists := files[name]; exists {
			return nil, ErrPackage
		}
		files[name] = data
	}
	names := make([]string, 0, len(files))
	total := 0
	for name, data := range files {
		total += len(data)
		if total > MaxPackageBytes {
			return nil, ErrPackage
		}
		names = append(names, name)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, name := range names {
		w, err := z.Create(name)
		if err != nil {
			return nil, ErrPackage
		}
		if _, err = w.Write(files[name]); err != nil {
			return nil, ErrPackage
		}
	}
	if err = z.Close(); err != nil {
		return nil, ErrPackage
	}
	// Recheck aggregate upload limits, case aliases and implicit parent paths
	// using exactly the same validation the privileged agent will perform.
	if _, err = Unpack(runtime, buf.Bytes()); err != nil {
		return nil, ErrPackage
	}
	return buf.Bytes(), nil
}
