package ops

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"

	"github.com/nakroteck/nakpanel/internal/types"
)

const (
	migrationUploadLimit   = 32 << 20
	migrationExpandedLimit = 128 << 20
	migrationEntryLimit    = 4096
)

var errMigrationArchive = errors.New("invalid migration ZIP or SHA-256")

// The top directory remains private to the agent until the full archive has
// passed checksum, CRC and size checks. The account cannot rename it because
// the subscription's home, domains and domain anchors are root-owned.
func stageMigrationArchive(ctx context.Context, id siteIdentity, input io.Reader, digest string) (types.FileMutationResult, error) {
	var empty types.FileMutationResult
	if len(digest) != 64 || id.uid <= 0 || id.gid <= 0 || filepath.Base(id.root) != "public_html" {
		return empty, errFileForbidden
	}
	var buf bytes.Buffer
	n, err := copyWithContext(ctx, &buf, io.LimitReader(input, migrationUploadLimit+1))
	if err != nil {
		return empty, err
	}
	sum := sha256.Sum256(buf.Bytes())
	if n > migrationUploadLimit || digest != hex.EncodeToString(sum[:]) {
		return empty, errMigrationArchive
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), n)
	if err != nil || len(zr.File) > migrationEntryLimit {
		return empty, errMigrationArchive
	}
	seen := map[string]bool{}
	var expanded uint64
	files := 0
	for _, f := range zr.File {
		name := strings.TrimSuffix(f.Name, "/")
		if !fs.ValidPath(name) || name == "." || f.NonUTF8 || strings.ContainsAny(name, "\\:") || strings.IndexFunc(name, unicode.IsControl) >= 0 || len(name) > 1024 || strings.Count(name, "/") > 31 || seen[strings.ToLower(name)] || f.Flags&1 != 0 || f.Mode()&^(fs.ModeDir|fs.ModePerm) != 0 || f.FileInfo().IsDir() != strings.HasSuffix(f.Name, "/") {
			return empty, errMigrationArchive
		}
		seen[strings.ToLower(name)] = true
		if f.FileInfo().IsDir() {
			if f.UncompressedSize64 != 0 {
				return empty, errMigrationArchive
			}
			continue
		}
		if f.UncompressedSize64 > migrationExpandedLimit-expanded {
			return empty, errMigrationArchive
		}
		expanded += f.UncompressedSize64
		files++
	}
	if files == 0 {
		return empty, errMigrationArchive
	}

	parent := filepath.Dir(id.root)
	if filepath.Base(filepath.Dir(parent)) != "domains" {
		return empty, errFileForbidden
	}
	for anchor, i := parent, 0; i < 3; anchor, i = filepath.Dir(anchor), i+1 {
		st, e := os.Lstat(anchor)
		if e != nil || !st.IsDir() || st.Mode().Perm()&0022 != 0 {
			return empty, errFileForbidden
		}
		stat, ok := st.Sys().(*syscall.Stat_t)
		if !ok || int(stat.Uid) != os.Geteuid() {
			return empty, errFileForbidden
		}
	}
	dir := "migration-" + digest[:16]
	destination := filepath.Join(parent, dir)
	if err = os.Mkdir(destination, 0700); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return empty, errors.New("migration directory already exists")
		}
		return empty, err
	}
	published := false
	defer func() {
		if !published {
			_ = os.RemoveAll(destination)
		}
	}()
	root, err := os.OpenRoot(destination)
	if err != nil {
		return empty, err
	}
	defer root.Close()
	for _, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		if f.FileInfo().IsDir() {
			if err = root.MkdirAll(strings.TrimSuffix(f.Name, "/"), 0700); err != nil {
				return empty, err
			}
			continue
		}
		if err = root.MkdirAll(path.Dir(f.Name), 0700); err != nil {
			return empty, err
		}
		if err = writeMigrationFile(ctx, root, f, id); err != nil {
			return empty, err
		}
	}
	// Directory chown also charges directory blocks against the tenant quota.
	err = fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if name != "." && entry.IsDir() {
			return root.Chown(name, id.uid, id.gid)
		}
		return nil
	})
	if err != nil {
		return empty, err
	}
	if err = ctx.Err(); err != nil {
		return empty, err
	}
	if err = os.Chown(destination, id.uid, id.gid); err != nil {
		return empty, err
	}
	published = true
	return types.FileMutationResult{Paths: []string{dir}}, nil
}

func writeMigrationFile(ctx context.Context, root *os.Root, f *zip.File, id siteIdentity) error {
	in, err := f.Open()
	if err != nil {
		return errMigrationArchive
	}
	defer in.Close()
	out, err := root.OpenFile(f.Name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	if err = out.Chown(id.uid, id.gid); err != nil {
		return err
	}
	n, err := copyWithContext(ctx, out, io.LimitReader(in, int64(f.UncompressedSize64)+1))
	if err != nil {
		return err
	}
	if uint64(n) != f.UncompressedSize64 {
		return errMigrationArchive
	}
	return out.Sync()
}
