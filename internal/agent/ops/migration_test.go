package ops

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStageMigrationArchive(t *testing.T) {
	root := filepath.Join(t.TempDir(), "acct", "domains", "shop.test", "public_html")
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	id := siteIdentity{root: root, uid: os.Getuid(), gid: os.Getgid()}
	if id.uid == 0 {
		id.uid = 65534
		id.gid = 65534
	}
	zipdata := func(names ...string) []byte {
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for _, name := range names {
			h := &zip.FileHeader{Name: name}
			h.SetMode(0777)
			if name == "symlink" {
				h.SetMode(os.ModeSymlink | 0777)
			}
			w, err := z.CreateHeader(h)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = w.Write([]byte("fixture bytes")); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	submit := func(ctx context.Context, b []byte, digest string) error {
		_, err := stageMigrationArchive(ctx, id, bytes.NewReader(b), digest)
		return err
	}
	for _, names := range [][]string{{"../outside"}, {"a/../outside"}, {"/root"}, {"a\\b"}, {"symlink"}, {"a", "A"}, {"a/b", "a"}, {"ok", "bad:path"}, {"a/./b"}} {
		b := zipdata(names...)
		if submit(t.Context(), b, fmt.Sprintf("%x", sha256.Sum256(b))) == nil {
			t.Fatalf("unsafe names: %v", names)
		}
	}
	b := zipdata("dir/index.php", "file.txt")
	digest := fmt.Sprintf("%x", sha256.Sum256(b))
	if submit(t.Context(), append(b, 1), digest) == nil {
		t.Fatal("mismatch accepted")
	}
	bad := bytes.Replace(b, []byte("fixture bytes"), []byte("corrupt bytes"), 1)
	if submit(t.Context(), bad, fmt.Sprintf("%x", sha256.Sum256(bad))) == nil {
		t.Fatal("bad CRC accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if submit(ctx, b, digest) == nil {
		t.Fatal("cancelled request accepted")
	}
	if entries, err := os.ReadDir(filepath.Dir(root)); err != nil || len(entries) != 1 {
		t.Fatalf("partial files retained: %v %v", entries, err)
	}
	if err := submit(t.Context(), b, digest); err != nil {
		t.Fatal(err)
	}
	if err := submit(t.Context(), b, digest); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("missing duplicate error: %v", err)
	}
	path := filepath.Join(filepath.Dir(root), "migration-"+digest[:16], "dir", "index.php")
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("permissions: %v %v", st, err)
	}
	if content, err := os.ReadFile(path); err != nil || string(content) != "fixture bytes" {
		t.Fatalf("content: %v %v", content, err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatal("web root changed")
	}
}
