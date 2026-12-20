package hostpg

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestUnsafeTargets(t *testing.T) {
	if (Target{9, strings.Repeat("a", 48), strings.Repeat("z", 48)}).Validate() != nil || ValidPassword("md5"+strings.Repeat("f", 32)) {
		t.Fatal("invalid identifier or password policy")
	}
	for _, name := range []string{strings.Repeat("a", 49), "pg_admin", "template1", "postgres", "nphostpg", "nakpanel", "app'", "a b", "db/other", "---", "public", "root"} {
		if (Target{9, "project", name}).Validate() == nil || (Target{9, name, "project"}).Validate() == nil {
			t.Fatal(name)
		}
	}
	for _, bad := range []string{"badpasswordvalue", "SCRAM-SHA-256$4096:aa$bb:cc", "md5" + strings.Repeat("1", 32)} {
		if ValidVerifier(bad) {
			t.Fatal("invalid verifier accepted")
		}
	}
}
func TestIsolatedCluster(t *testing.T) {
	bin := os.Getenv("NAKPANEL_TEST_POSTGRES_BIN")
	if bin == "" {
		t.Skip("set NAKPANEL_TEST_POSTGRES_BIN to the directory containing initdb")
	}
	if os.Geteuid() == 0 {
		t.Skip("initdb requires a non-root test account")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	root, err := os.MkdirTemp("/tmp", "npg-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	dir, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	port, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c := cluster{socket: dir, owner: Owner, data: dir + "/db", bin: bin, port: uint16(port.Addr().(*net.TCPAddr).Port)}
	port.Close()
	run := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command(bin+"/"+name, args...)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "LC_ALL=C"}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %v %.360s", name, err, out)
		}
	}
	run("initdb", "-D", c.data, "--auth-local=peer", "--auth-host=scram-sha-256", "-U", Owner, "--encoding=UTF8", "--locale=C")
	who, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	write := func(filename, body string) {
		if err := os.WriteFile(c.data+"/"+filename, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	c.peer = who.Username
	write("pg_hba.conf", "local all all peer map=nakpanel\nhost all nphostpg 127.0.0.1/32 reject\nhost all all 127.0.0.1/32 scram-sha-256\n")
	write("pg_ident.conf", "nakpanel "+who.Username+" all\n")
	write("postgresql.conf", fmt.Sprintf("cluster_name='nakpanel-hosting'\nlisten_addresses='127.0.0.1'\nport=%d\nunix_socket_directories='%s'\npassword_encryption='scram-sha-256'\nlog_min_error_statement='panic'\n", c.port, c.socket))
	run("pg_ctl", "-D", c.data, "-l", dir+"/pg.log", "-w", "start")
	defer run("pg_ctl", "-D", c.data, "stop", "-m", "immediate")
	db, err := c.connect(ctx, "postgres", Owner, "")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	schema, err := os.ReadFile("../../deploy/install/hosting-postgresql.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := strings.NewReplacer(Data, c.data, Socket, c.socket, "5447", strconv.Itoa(int(c.port))).Replace(string(schema))
	if _, err = db.Exec(ctx, sql); err != nil {
		t.Fatal(err)
	}
	wrong := c
	wrong.data = c.data + "-foreign"
	if _, err = wrong.admin(ctx); err == nil {
		t.Fatal("accepted wrong data directory")
	}
	wrong = c
	wrong.peer = "wrong"
	if _, err = wrong.admin(ctx); err == nil {
		t.Fatal("accepted foreign account mapping")
	}
	a := Target{1, "app_alpha", "tenant_alpha"}
	b := Target{2, "app_beta", "tenant_beta"}
	const pass = "isolated_fixture_123456"
	for _, target := range []Target{a, b} {
		if err = c.ensure(ctx, target, pass); err != nil {
			t.Fatal(err)
		}
	}
	for _, database := range []string{b.Name, "postgres", "template1"} {
		if conn, err := c.connect(ctx, database, a.Principal, pass); err == nil {
			conn.Close(ctx)
			t.Fatal("cross-scope connection", database)
		}
	}
	tenant, err := c.connect(ctx, a.Name, a.Principal, pass)
	if err != nil {
		t.Fatal(err)
	}
	defer tenant.Close(ctx)
	_, err = tenant.Exec(ctx, `CREATE TABLE public.notes(value text);INSERT INTO public.notes VALUES('first')`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tenant.Exec(ctx, "CREATE ROLE unauthorized_role"); err == nil {
		t.Fatal("customer role allowed to create roles")
	}
	if _, err = tenant.Exec(ctx, "CREATE DATABASE unauthorized_db"); err == nil {
		t.Fatal("customer role allowed to create databases")
	}
	if err = c.ensure(ctx, Target{3, a.Name, b.Principal}, pass); err == nil {
		t.Fatal("adopted another database")
	}
	if info, err := c.inspect(ctx, a); err != nil || info.Tables != 1 || info.Total == 0 || len(info.Largest) != 1 {
		t.Fatal(info, err)
	}
	var dump bytes.Buffer
	if err = c.archive(ctx, a, nil, &dump); err != nil || !bytes.HasPrefix(dump.Bytes(), []byte("PGDMP")) {
		t.Fatal(err)
	}
	if _, err = tenant.Exec(ctx, "UPDATE public.notes SET value='second'"); err != nil {
		t.Fatal(err)
	}
	if err = c.archive(ctx, a, bytes.NewReader(dump.Bytes()[:dump.Len()/2]), nil); err == nil {
		t.Fatal("accepted truncated archive")
	}
	var unchanged string
	if err = tenant.QueryRow(ctx, "SELECT value FROM public.notes").Scan(&unchanged); err != nil || unchanged != "second" {
		t.Fatal("failed restore changed database", err)
	}
	if err = c.archive(ctx, a, bytes.NewReader(dump.Bytes()), nil); err != nil {
		t.Fatal(err)
	}
	var result string
	if err = tenant.QueryRow(ctx, "SELECT value FROM public.notes").Scan(&result); err != nil || result != "first" {
		t.Fatal(result, err)
	}
	if err = c.ensure(ctx, a, "replaced_pass_123456"); err != nil {
		t.Fatal(err)
	}
	if conn, err := c.connect(ctx, a.Name, a.Principal, pass); err == nil {
		conn.Close(ctx)
		t.Fatal("old password accepted")
	}
	verifier, err := c.verifier(ctx, a)
	if err != nil || !ValidVerifier(verifier) {
		t.Fatal("missing verifier")
	}
	if err = c.remove(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err = c.remove(ctx, a); err != nil {
		t.Fatal("idempotent remove", err)
	}
	if err = c.ensure(ctx, a, pass); err == nil {
		t.Fatal("retired target recreated")
	}
	a.DatabaseID = 5
	if err = c.ensure(ctx, a, verifier); err != nil {
		t.Fatal("recovery verifier", err)
	}
	if err = c.archive(ctx, a, bytes.NewReader(dump.Bytes()), nil); err != nil {
		t.Fatal("restore after recreation", err)
	}
	if conn, err := c.connect(ctx, a.Name, a.Principal, "replaced_pass_123456"); err != nil {
		t.Fatal("restored login", err)
	} else {
		conn.Close(ctx)
	}
	if _, err = c.verifier(ctx, b); err != nil {
		t.Fatal("unrelated tenant changed", err)
	}
}
