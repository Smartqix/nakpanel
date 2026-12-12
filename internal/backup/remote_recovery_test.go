package backup

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// All SSH and object storage traffic stays on loopback. The SFTP server uses
// an isolated in-memory filesystem and a disposable host identity.
func localSFTP(t *testing.T) (map[string]any, []byte) {
	t.Helper()
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(key)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	handlers := sftp.InMemHandler()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(15 * time.Second))
				server, channels, requests, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					return
				}
				defer server.Close()
				go ssh.DiscardRequests(requests)
				for ch := range channels {
					stream, reqs, err := ch.Accept()
					if err != nil {
						return
					}
					for req := range reqs {
						req.Reply(req.Type == "subsystem", nil)
						if req.Type == "subsystem" {
							srv := sftp.NewRequestServer(stream, handlers)
							_ = srv.Serve()
							_ = srv.Close()
							return
						}
					}
				}
			}()
		}
	}()
	return map[string]any{"host": "127.0.0.1", "port": listener.Addr().(*net.TCPAddr).Port, "username": "fixture", "path": "/remote", "host_key": ssh.FingerprintSHA256(key.PublicKey())}, []byte(`{"password":"fixture"}`)
}
func TestRemoteBackupCoverage(t *testing.T) {
	key := testKey(t)
	var data bytes.Buffer
	writer, err := NewArchiveWriter(&data, key)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []struct{ name, content string }{
		{ManifestName, `{"format_version":1,"include_mail_data":true,"tenant_databases":["site"]}`},
		{TreePrefix + "var/lib/stalwart/data/CURRENT", "MANIFEST-1"},
		{TreePrefix + "var/lib/stalwart/data/MANIFEST-1", "store"},
		{MariaDBPrefix + "site.sql.gz", "dump"},
		{TreePrefix + "etc/letsencrypt/renewal/webmail.test.conf", "fixture renewal state"},
	} {
		if err = writer.AddBytes(e.name, []byte(e.content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	fake := &fakeS3{objects: map[string][]byte{}, uploads: map[string]map[int][]byte{}, access: "AK", secret: "SK", region: "us-east-1", t: t}
	s3, server := newFakeS3Destination(t, fake)
	defer server.Close()
	config, credential := localSFTP(t)
	settings, _ := json.Marshal(config)
	remote, err := NewDestination("sftp", settings, credential)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for name, d := range map[string]Destination{"sftp": remote, "s3": s3} {
		t.Run(name, func(t *testing.T) {
			if err := d.Probe(ctx); err != nil {
				t.Fatal(err)
			}
			if err := d.Put(ctx, "recovery.nkbk", bytes.NewReader(data.Bytes()), int64(data.Len())); err != nil {
				t.Fatal(err)
			}
			r, _, err := d.Open(ctx, "recovery.nkbk")
			if err != nil {
				t.Fatal(err)
			}
			raw, err := io.ReadAll(r)
			r.Close()
			if err != nil || !bytes.Equal(raw, data.Bytes()) {
				t.Fatal("remote readback mismatch", err)
			}
			if err := CheckArchiveIntegrity(bytes.NewReader(raw), key); err != nil {
				t.Fatal(err)
			}
			raw[len(raw)-1] ^= 1
			if CheckArchiveIntegrity(bytes.NewReader(raw), key) == nil {
				t.Fatal("corrupted archive accepted")
			}
			if err = d.Delete(ctx, "recovery.nkbk"); err != nil {
				t.Fatal(err)
			}
			if _, _, err = d.Open(ctx, "recovery.nkbk"); err == nil {
				t.Fatal("archive still present")
			}
		})
	}
	delete(config, "host_key")
	settings, _ = json.Marshal(config)
	if _, err = NewDestination("sftp", settings, credential); err == nil {
		t.Fatal("unpinned SFTP accepted")
	}
	if _, err = NewDestination("s3", []byte(`{"endpoint":"http://storage.test","bucket":"bucket"}`), []byte(`{"access_key":"a","secret_key":"s"}`)); err == nil {
		t.Fatal("unencrypted remote transport accepted")
	}
}
func TestPromisedBackupContentRequired(t *testing.T) {
	for _, m := range []Manifest{{IncludeMailData: true}, {TenantDatabases: []string{"absent"}}} {
		var data bytes.Buffer
		key := testKey(t)
		w, _ := NewArchiveWriter(&data, key)
		manifest, _ := json.Marshal(m)
		if err := w.AddBytes(ManifestName, manifest, 0600); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if CheckArchiveIntegrity(&data, key) == nil {
			t.Fatal("incomplete recovery point accepted")
		}
	}
}
