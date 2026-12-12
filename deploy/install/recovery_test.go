package install

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Execute the installer's rollback against a randomly named database on the
// explicitly supplied test socket. Never run sudo, systemctl or use nakpanel.
func TestUpgradeStagedRestore(t *testing.T) {
	sock := os.Getenv("NAKPANEL_DR_TEST_SOCKET")
	if sock == "" {
		t.Skip("requires disposable PostgreSQL socket")
	}
	if !filepath.IsAbs(sock) || strings.ContainsAny(sock, ", \n") {
		t.Fatal("local socket only")
	}
	dir := t.TempDir()
	var nonce [8]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("np_upgrade_%x", nonce)
	run := func(tool string, args ...string) []byte {
		cmd := exec.Command(tool, append([]string{"-h", sock}, args...)...)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s %v %s", tool, err, stderr.String())
		}
		return out
	}
	run("createdb", name)
	defer run("dropdb", name)
	sql := func(q string) string {
		return strings.TrimSpace(string(run("psql", "-X", "-At", "-v", "ON_ERROR_STOP=1", "-d", name, "-c", q)))
	}
	sql("CREATE TABLE state AS SELECT i,md5(i::text) AS val FROM generate_series(1,2000) i")
	dump := run("pg_dump", "-Fc", name)
	sql("DELETE FROM state WHERE i>1")
	installer, err := os.ReadFile("install.sh")
	if err != nil {
		t.Fatal(err)
	}
	fn := regexp.MustCompile(`(?ms)^rollback_database_from_dump\(\) \{.*?^\}`).FindString(string(installer))
	if fn == "" {
		t.Fatal("rollback function missing")
	}
	// All SQL identifiers and service-role references in this function are
	// namespaced. File and DSN strings below follow the same substitution.
	fn = strings.ReplaceAll(fn, "nakpanel", name)
	path := filepath.Join(dir, name+"-before-upgrade.dump")
	script := `set -euo pipefail
backup_dir=$1
dump_taken=1
DB_DSN="postgres:///$2?host=/var/run/postgresql&sslmode=disable"
systemctl(){ :; }
sudo(){
  shift 2
  local tool=$1
  shift
  case "$tool" in
    createdb) shift 2 ;;
    pg_restore|psql|dropdb) ;;
    *) return 99 ;;
  esac
  command "$tool" -h "$TEST_SOCKET" "$@"
}
` + fn + "\nrollback_database_from_dump\n"
	for _, tc := range []struct {
		data    []byte
		want    string
		success bool
	}{{dump[:len(dump)/2], "1", false}, {dump, "2000", true}} {
		if err = os.WriteFile(path, tc.data, 0600); err != nil {
			t.Fatal(err)
		}
		run("pg_restore", "--list", path)
		cmd := exec.Command("bash", "-c", script, "test", dir, name)
		cmd.Env = append(os.Environ(), "TEST_SOCKET="+sock)
		out, err := cmd.CombinedOutput()
		if (err == nil) != tc.success || (!tc.success && !bytes.Contains(out, []byte("staged restore failed"))) {
			t.Fatalf("restore: %s %v", out, err)
		}
		if got := sql("SELECT count(*) FROM state"); got != tc.want {
			t.Fatalf("got %s want %s", got, tc.want)
		}
	}
}
