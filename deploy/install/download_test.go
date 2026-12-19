package install

import (
	"os"
	"strings"
	"testing"
)

func TestComponentDownloadsHaveDeadlines(t *testing.T) {
	for name, want := range map[string]int{"stalwart.sh": 1, "roundcube.sh": 2, "sury.sh": 2, "database-manager-install.sh": 1} {
		contents, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, line := range strings.Split(string(contents), "\n") {
			if !strings.HasPrefix(strings.TrimSpace(line), "curl ") {
				continue
			}
			found++
			for _, flag := range []string{"--connect-timeout 15", "--max-time 300", "--speed-limit 1024", "--speed-time 45", "--retry 3", "--retry-max-time 600", "--proto '=https'", "--proto-redir '=https'"} {
				if !strings.Contains(line, flag) {
					t.Errorf("%s missing %s", name, flag)
				}
			}
		}
		if found != want {
			t.Errorf("%s: checked %d downloads, want %d", name, found, want)
		}
	}
}
