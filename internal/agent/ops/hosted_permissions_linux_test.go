//go:build linux

package ops

import (
	"context"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"

	"github.com/nakroteck/nakpanel/internal/types"
)

func TestSecureHostedDocumentTreeKeepsWordPressConfigPrivate(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires root to exercise hosted file ownership")
	}
	root := t.TempDir()
	config := filepath.Join(root, "wp-config.php")
	index := filepath.Join(root, "index.php")
	if err := os.WriteFile(config, []byte("private"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(index, []byte("public"), 0o644); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := secureHostedDocumentTree(root); err != nil {
			t.Fatal(err)
		}
	}
	for _, item := range []struct {
		path string
		want os.FileMode
	}{{config, 0o600}, {index, 0o640}} {
		info, err := os.Stat(item.path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != item.want {
			t.Errorf("%s mode = %04o, want %04o", filepath.Base(item.path), got, item.want)
		}
	}
}

type stagingPermissionRunner struct {
	failOnce bool
}

func (r *stagingPermissionRunner) Run(_ context.Context, name string, _ ...string) ([]byte, error) {
	if name != "chown" {
		return nil, errors.New("unexpected staging command")
	}
	if r.failOnce {
		r.failOnce = false
		return nil, errors.New("simulate publish failure")
	}
	return nil, nil
}

func TestStagingRestoresWebAccessOnPublishAndRollback(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("requires root for hosted group changes")
	}
	group, err := user.LookupGroup("www-data")
	if err != nil {
		t.Fatal(err)
	}
	for _, rollback := range []bool{false, true} {
		t.Run(map[bool]string{false: "publish", true: "rollback"}[rollback], func(t *testing.T) {
			home := t.TempDir()
			root := func(domain string) string {
				return filepath.Join(home, "siteusr", "domains", domain, "public_html")
			}
			for _, domain := range []string{"source.test", "target.test"} {
				if err := os.MkdirAll(root(domain), 0750); err != nil {
					t.Fatal(err)
				}
				for _, file := range []string{"index.php", ".env"} {
					if err := os.WriteFile(filepath.Join(root(domain), file), []byte(domain), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			p := NewHostingToolkitProvisioner(HostingToolkitOptions{HomeRoot: home, StagingRoot: t.TempDir(), Runner: &stagingPermissionRunner{failOnce: rollback}})
			_, err := p.RunStagingOperation(t.Context(), types.RunStagingOperationReq{
				OperationID: 1, SourceSiteID: 10, TargetSiteID: 20, Username: "siteusr",
				SourceDomain: "source.test", TargetDomain: "target.test", Direction: "promote",
			})
			if (err != nil) != rollback {
				t.Fatalf("staging error = %v", err)
			}
			for name, mode := range map[string]os.FileMode{".": 0750, "index.php": 0640, ".env": 0600} {
				path := filepath.Join(root("target.test"), name)
				info, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				if strconv.Itoa(int(info.Sys().(*syscall.Stat_t).Gid)) != group.Gid || info.Mode().Perm() != mode || info.IsDir() && info.Mode()&os.ModeSetgid == 0 {
					t.Fatalf("incorrect hosted permissions for %q: %v", path, info)
				}
				if info.IsDir() {
					continue
				}
				want := "target.test"
				if name == "index.php" && !rollback {
					want = "source.test"
				}
				if data, err := os.ReadFile(path); err != nil || string(data) != want {
					t.Errorf("unexpected staged file %q: %v", name, err)
				}
			}
		})
	}
}
