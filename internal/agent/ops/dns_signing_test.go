package ops

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInactiveSignerCache(t *testing.T) {
	dir := t.TempDir()
	master, include := filepath.Join(dir, "master"), filepath.Join(dir, "example.test.conf")
	files := []string{"master", "Kexample.test.key", "Kexample.test.private", "Kexample.test.state", "master.signed", "master.signed.jnl", "master.jbk"}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("keep"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, active := range []bool{true, false} {
		cfg := "type master;"
		if active {
			cfg += " inline-signing yes;"
		}
		if err := os.WriteFile(include, []byte(cfg), 0600); err != nil {
			t.Fatal(err)
		}
		if err := resetInactiveSigner(master, include); err != nil {
			t.Fatal(err)
		}
		for i, name := range files {
			b, err := os.ReadFile(filepath.Join(dir, name))
			if active || i < 4 {
				if err != nil || string(b) != "keep" {
					t.Errorf("lost %s", name)
				}
			} else if !os.IsNotExist(err) {
				t.Errorf("retained %s", name)
			}
		}
	}
	if err := os.Symlink(master, master+".signed"); err != nil {
		t.Fatal(err)
	}
	if resetInactiveSigner(master, include) == nil {
		t.Fatal("accepted link")
	}
}
