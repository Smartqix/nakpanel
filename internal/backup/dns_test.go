package backup

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDNSRestoreOwnership(t *testing.T) {
	d := dnsRestore{uid: 101, gid: 102}
	for _, tc := range []struct {
		path     string
		uid, gid int
		mode     int64
	}{
		{signingRoot + "/", 0, 102, 0750},
		{signingRoot + "/zone-1/", 101, 102, 0700},
		{signingRoot + "/zone-1/master", 0, 102, 0644},
		{signingRoot + "/zone-1/Kexample.test.+013+456.private", 101, 102, 0600},
		{signingRoot + "/zone-1/master.signed.jnl", 101, 102, 0600},
		{challengeRoot + "/", 0, 0, 0700}, {challengeRoot + "/example.test", 0, 0, 0600},
	} {
		h := &tar.Header{Name: TreePrefix + tc.path[1:], Typeflag: tar.TypeReg, Mode: 0777, Uid: 501, Gid: 502}
		if strings.HasSuffix(tc.path, "/") {
			h.Typeflag = tar.TypeDir
		}
		if err := d.prepare(h); err != nil || h.Mode != tc.mode || h.Uid != tc.uid || h.Gid != tc.gid {
			t.Fatal(tc.path, h, err)
		}
	}
	for _, name := range []string{signingRoot + "/zone-0/master", signingRoot + "/zone-01/master", signingRoot + "/zone-1/link/file", challengeRoot + "/extra/file", signingRoot + "/zone-2/../zone-1/master"} {
		h := &tar.Header{Name: TreePrefix + name[1:], Typeflag: tar.TypeReg}
		if d.prepare(h) == nil {
			t.Fatal("accepted malformed DNS archive", name)
		}
	}
}
func TestDNSBackupIntegrityRejectsLinks(t *testing.T) {
	for _, root := range []string{signingRoot, challengeRoot} {
		for _, link := range []bool{false, true} {
			src := t.TempDir()
			dir := src
			if root == signingRoot {
				dir = filepath.Join(src, "zone-12")
				if err := os.Mkdir(dir, 0700); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(dir, "key"), []byte("synthetic"), 0600); err != nil {
				t.Fatal(err)
			}
			if link {
				if err := os.Symlink("key", filepath.Join(dir, "link")); err != nil {
					t.Fatal(err)
				}
			}
			key := testKey(t)
			var buf bytes.Buffer
			w, err := NewArchiveWriter(&buf, key)
			if err != nil {
				t.Fatal(err)
			}
			if err = w.AddBytes(ManifestName, []byte(`{"format_version":1}`), 0600); err != nil {
				t.Fatal(err)
			}
			if err = w.AddTreeMapped(src, root, nil); err != nil {
				t.Fatal(err)
			}
			if err = w.Close(); err != nil {
				t.Fatal(err)
			}
			err = CheckArchiveIntegrity(bytes.NewReader(buf.Bytes()), key)
			if (err != nil) != link {
				t.Fatal(root, link, err)
			}
		}
	}
}
