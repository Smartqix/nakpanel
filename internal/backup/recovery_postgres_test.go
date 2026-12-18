package backup

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Exercise the real dump and restore tools on two disposable local databases.
// Only the operator's explicit test socket is used. The S3 fixture is loopback.
func TestEncryptedRemotePostgresRecovery(t *testing.T) {
	socket := os.Getenv("NAKPANEL_DR_TEST_SOCKET")
	if socket == "" {
		t.Skip("requires disposable local PostgreSQL socket")
	}
	if !strings.HasPrefix(socket, "/") || strings.ContainsAny(socket, ", \n") {
		t.Fatal("expected a local PostgreSQL socket")
	}
	started := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	run := func(input []byte, tool string, args ...string) []byte {
		cmd := exec.CommandContext(ctx, tool, append([]string{"-h", socket}, args...)...)
		cmd.Stdin = bytes.NewReader(input)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		output, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: %v %s", tool, err, stderr.String())
		}
		return output
	}
	var id [8]byte
	if _, err := rand.Read(id[:]); err != nil {
		t.Fatal(err)
	}
	src, dst := fmt.Sprintf("np_dr_source_%x", id), fmt.Sprintf("np_dr_target_%x", id)
	for _, name := range []string{src, dst} {
		run(nil, "createdb", name)
		defer run(nil, "dropdb", name)
	}
	run(nil, "psql", "-X", "-v", "ON_ERROR_STOP=1", "-d", src, "-c", "CREATE TABLE tenants(id int primary key, domain text); INSERT INTO tenants VALUES (1,'one.test'),(2,'two.test')")
	run(nil, "psql", "-X", "-v", "ON_ERROR_STOP=1", "-d", src, "-c", `CREATE TABLE site_traffic_cursors(
site_id bigint PRIMARY KEY, device_id bigint, inode bigint, byte_offset bigint,
period_start date, traffic_bytes bigint, updated_at timestamptz);
INSERT INTO site_traffic_cursors VALUES(1,2,3,4,'2026-12-01',98765,now())`)
	dump := run(nil, "pg_dump", "-Fc", src)
	key := testKey(t)
	var buf bytes.Buffer
	writer, err := NewArchiveWriter(&buf, key)
	if err != nil {
		t.Fatal(err)
	}
	manifest, _ := json.Marshal(Manifest{FormatVersion: 1, KeyFingerprint: Fingerprint(key)})
	if err = writer.AddBytes(ManifestName, manifest, 0600); err != nil {
		t.Fatal(err)
	}
	if err = writer.AddBytes(PostgresDumpName, dump, 0600); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	fake := &fakeS3{objects: map[string][]byte{}, uploads: map[string]map[int][]byte{}, access: "AK", secret: "SK", region: "us-east-1", t: t}
	dest, server := newFakeS3Destination(t, fake)
	defer server.Close()
	if err = dest.Put(ctx, "dr.nkbk", bytes.NewReader(buf.Bytes()), int64(buf.Len())); err != nil {
		t.Fatal(err)
	}
	srcFile, _, err := dest.Open(ctx, "dr.nkbk")
	if err != nil {
		t.Fatal(err)
	}
	defer srcFile.Close()
	raw, err := io.ReadAll(srcFile)
	if err != nil || !bytes.Equal(raw, buf.Bytes()) {
		t.Fatal("archive bytes changed", err)
	}
	if err = CheckArchiveIntegrity(bytes.NewReader(raw), key); err != nil {
		t.Fatal(err)
	}
	reader, err := NewArchiveReader(bytes.NewReader(raw), key)
	if err != nil {
		t.Fatal(err)
	}
	for {
		h, err := reader.Next()
		if err != nil {
			t.Fatal(err)
		}
		if h.Name == PostgresDumpName {
			recovered, err := io.ReadAll(reader)
			if err != nil {
				t.Fatal(err)
			}
			run(recovered, "pg_restore", "--exit-on-error", "-d", dst)
			break
		}
	}
	run(nil, "psql", "-X", "-v", "ON_ERROR_STOP=1", "-d", dst, "-c", resetRestoredTrafficCursors)
	cursor := run(nil, "psql", "-X", "-At", "-d", dst, "-c", "SELECT device_id,inode,byte_offset,period_start,traffic_bytes FROM site_traffic_cursors")
	if strings.TrimSpace(string(cursor)) != "0|0|0|2026-12-01|98765" {
		t.Fatalf("restore must retain measured traffic but drop source log identity: %s", cursor)
	}
	got := run(nil, "psql", "-X", "-At", "-d", dst, "-c", "SELECT id,domain FROM tenants ORDER BY id")
	if string(got) != "1|one.test\n2|two.test\n" {
		t.Fatal("ownership changed")
	}
	t.Logf("two-tenant dump, encrypted upload, readback and restore: %s", time.Since(started))
}
