package ops

import (
	"archive/tar"
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

type websiteLink struct{ name, target string }

// A relative link can use .. within the website (e.g. public/storage). Resolve
// it lexically, never by reading its target under the agent identity.
func safeWebsiteLink(name, target string) bool {
	if !fs.ValidPath(name) || name == "." || target == "" || path.Clean(target) != target || path.IsAbs(target) || strings.ContainsAny(target, "\x00\\") || strings.Contains(name, "\\") {
		return false
	}
	// Reject internal ".." components before resolving a link. Traversing such a component after another link can escape a lexical check.
	dest := path.Join(path.Dir(name), target)
	return dest != ".." && !strings.HasPrefix(dest, "../")
}

func writeWebsiteTree(ctx context.Context, writer *tar.Writer, homeRoot, docroot string) error {
	rel, err := filepath.Rel(homeRoot, docroot)
	if err != nil || !filepath.IsLocal(rel) || rel == "." {
		return errors.New("invalid document root")
	}
	home, err := os.OpenRoot(homeRoot)
	if err != nil {
		return err
	}
	defer home.Close()
	// Pin each directory by descriptor and reject any changed or linked ancestor.
	root := home
	for _, segment := range strings.Split(rel, string(filepath.Separator)) {
		before, err := root.Lstat(segment)
		if err != nil || !before.IsDir() {
			return errors.New("website path must contain only directories")
		}
		dir, err := root.OpenRoot(segment)
		if err != nil {
			return err
		}
		defer dir.Close()
		after, err := dir.Stat(".")
		if err != nil || !os.SameFile(before, after) {
			return errors.New("website path changed during backup")
		}
		root = dir
	}
	buf := make([]byte, 64<<10)
	return fs.WalkDir(root.FS(), ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		hdr := tar.Header{Name: "files/" + name, Mode: int64(info.Mode().Perm()), ModTime: time.Unix(0, 0).UTC()}
		switch {
		case info.IsDir():
			hdr.Typeflag = tar.TypeDir
			hdr.Name += "/"
			return writer.WriteHeader(&hdr)
		case info.Mode()&fs.ModeSymlink != 0:
			link, err := root.Readlink(name)
			if err != nil {
				return err
			}
			if filepath.IsAbs(link) {
				if !strings.HasPrefix(filepath.Clean(link), docroot+string(filepath.Separator)) {
					return errors.New("website link points outside the document root")
				}
				link, err = filepath.Rel(filepath.Dir(filepath.Join(docroot, name)), link)
				if err != nil {
					return err
				}
			}
			if !safeWebsiteLink(name, link) {
				return errors.New("website link points outside the document root")
			}
			hdr.Typeflag, hdr.Linkname = tar.TypeSymlink, link
			return writer.WriteHeader(&hdr)
		case !info.Mode().IsRegular():
			return errors.New("unsupported website file type")
		}
		f, err := root.OpenFile(name, os.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		actual, err := f.Stat()
		if err != nil || !actual.Mode().IsRegular() || !os.SameFile(info, actual) {
			return errors.New("file changed during backup")
		}
		hdr.Typeflag, hdr.Size = tar.TypeReg, actual.Size()
		if err = writer.WriteHeader(&hdr); err != nil {
			return err
		}
		for remaining := actual.Size(); remaining > 0; {
			if err = ctx.Err(); err != nil {
				return err
			}
			n, err := f.Read(buf[:min(remaining, int64(len(buf)))])
			if err != nil {
				return err
			}
			if _, err = writer.Write(buf[:n]); err != nil {
				return err
			}
			remaining -= int64(n)
		}
		last, err := f.Stat()
		if err != nil || last.Size() != actual.Size() || !last.ModTime().Equal(actual.ModTime()) {
			return errors.New("file changed during backup")
		}
		return nil
	})
}
