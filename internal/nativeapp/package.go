package nativeapp

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/nakroteck/nakpanel/internal/types"
)

const MaxPackageFiles = 128
const MaxPackageBytes = 4 << 20
const MaxPackageFileBytes = 1 << 20

var ErrPackage = errors.New("invalid native application package")
var packageSegment = regexp.MustCompile(`^[A-Za-z0-9_@-][A-Za-z0-9_@. -]{0,99}$`)

func EntryPoint(runtime Runtime) string {
	switch runtime {
	case Node:
		return "app.mjs"
	case Python:
		return "app.py"
	}
	return ""
}

// Never use archive-supplied modes, commands, links or metadata during publish.
func PackagePath(name string, dir bool) bool {
	if !fs.ValidPath(name) || name == "." || len(name) > 240 || strings.Count(name, "/") > 8 {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if !packageSegment.MatchString(part) || strings.HasSuffix(part, " ") || strings.HasSuffix(part, ".") || part == "__MACOSX" || part == "__pycache__" {
			return false
		}
	}
	if dir {
		return true
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".js", ".mjs", ".cjs", ".py", ".json", ".html", ".css", ".txt", ".md", ".csv", ".xml", ".svg", ".png", ".gif", ".ico", ".jpg", ".jpeg", ".webp", ".woff", ".woff2":
		return true
	}
	return false
}

// Unpack reads only a bounded amount of data. It is run separately by the
// panel and the agent. Files are not published until the whole ZIP validates.
func Unpack(runtime Runtime, raw []byte) (map[string][]byte, error) {
	if EntryPoint(runtime) == "" {
		return nil, ErrPackage
	}
	files, err := unpackFiles(raw, "")
	if err != nil {
		return nil, err
	}
	entry := files[EntryPoint(runtime)]
	if len(bytes.TrimSpace(entry)) == 0 || len(entry) > types.MaxNativeSource {
		return nil, ErrPackage
	}
	return files, nil
}

func unpackFiles(raw []byte, prefix string) (map[string][]byte, error) {
	if len(raw) == 0 || len(raw) > types.MaxNativeArchive {
		return nil, ErrPackage
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(z.File) == 0 || len(z.File) > MaxPackageFiles {
		return nil, ErrPackage
	}
	files := map[string][]byte{}
	paths := map[string]string{}
	explicit := map[string]bool{}
	remaining := uint64(MaxPackageBytes)
	for _, entry := range z.File {
		dir := entry.Mode().IsDir()
		name := strings.TrimSuffix(entry.Name, "/")
		if prefix != "" && !strings.HasPrefix(name, prefix+"/") && !(dir && name == prefix) {
			return nil, ErrPackage
		}
		if !PackagePath(name, dir) || explicit[name] || entry.Flags&1 != 0 || entry.NonUTF8 || entry.Method != zip.Store && entry.Method != zip.Deflate || entry.UncompressedSize64 > MaxPackageFileBytes || entry.UncompressedSize64 > remaining {
			return nil, ErrPackage
		}
		explicit[name] = true
		// Include implicit parents in collision checks. A file can never double
		// as a directory, and case aliases are rejected on every platform.
		for part := name; part != "."; part = path.Dir(part) {
			key := strings.ToLower(part)
			canonical := part
			if dir || part != name {
				canonical += "/"
			}
			if existing, ok := paths[key]; ok && existing != canonical {
				return nil, ErrPackage
			}
			paths[key] = canonical
		}
		if dir {
			if entry.Mode().Type() != fs.ModeDir || entry.UncompressedSize64 != 0 || entry.Name != name+"/" {
				return nil, ErrPackage
			}
			continue
		}
		if !entry.Mode().IsRegular() || name != entry.Name {
			return nil, ErrPackage
		}
		file, e := entry.Open()
		if e != nil {
			return nil, ErrPackage
		}
		data, e := io.ReadAll(io.LimitReader(file, int64(entry.UncompressedSize64)+1))
		closeErr := file.Close()
		if e != nil || closeErr != nil || uint64(len(data)) != entry.UncompressedSize64 {
			return nil, ErrPackage
		}
		switch strings.ToLower(path.Ext(name)) {
		case ".py", ".mjs", ".js", ".cjs", ".json":
			if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
				return nil, ErrPackage
			}
		}
		remaining -= uint64(len(data))
		files[name] = data
	}
	return files, nil
}

// Inventory binds a selected release to every retained file, independent of
// ZIP entry order and compression. Used at activation and in backup readback.
type Inventory struct {
	digests    map[string][sha256.Size]byte
	total      int
	validEntry map[string]bool
}

func (i *Inventory) Add(name string, data []byte) error {
	if !PackagePath(name, false) || i.total+len(data) > MaxPackageBytes || len(data) > MaxPackageFileBytes || len(i.digests) >= MaxPackageFiles {
		return ErrPackage
	}
	if i.digests == nil {
		i.digests = make(map[string][sha256.Size]byte)
	}
	if _, ok := i.digests[name]; ok {
		return ErrPackage
	}
	if name == EntryPoint(Node) || name == EntryPoint(Python) {
		if i.validEntry == nil {
			i.validEntry = map[string]bool{}
		}
		i.validEntry[name] = len(bytes.TrimSpace(data)) > 0 && len(data) <= types.MaxNativeSource && utf8.Valid(data) && bytes.IndexByte(data, 0) < 0
	}
	i.digests[name] = sha256.Sum256(data)
	i.total += len(data)
	return nil
}
func (i Inventory) Sum() string {
	names := make([]string, 0, len(i.digests))
	for name := range i.digests {
		names = append(names, name)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, name := range names {
		fmt.Fprintf(h, "%s %x\n", name, i.digests[name])
	}
	return hex.EncodeToString(h.Sum(nil))
}
func (i Inventory) Match(r Release) bool {
	if !i.validEntry[EntryPoint(r.Runtime)] {
		return false
	}
	if r.PackageSHA256 == "" {
		return len(i.digests) == 1
	}
	return r.PackageSHA256 == i.Sum()
}
