package backup_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

func TestIncrementalResticSFTP(t *testing.T) {
	if os.Getenv("NAKPANEL_RESTIC_TEST_BIN") == "" {
		t.Skip("requires an absolute path to a real Restic binary")
	}
	_, host, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewSignerFromKey(host)
	if err != nil {
		t.Fatal(err)
	}
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := ssh.MarshalPrivateKey(private, "test")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(c ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if c.User() == "fixture" && bytes.Equal(k.Marshal(), expected.Marshal()) {
			return nil, nil
		}
		return nil, fmt.Errorf("unrecognized test key")
	}}
	cfg.AddHostKey(key)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	port := listener.Addr().(*net.TCPAddr).Port
	dir := t.TempDir()
	id, pin := filepath.Join(dir, "identity"), filepath.Join(dir, "pin")
	if err = os.WriteFile(id, pem.EncodeToMemory(identity), 0600); err != nil {
		t.Fatal(err)
	}
	hosts := fmt.Sprintf("[127.0.0.1]:%d %s", port, ssh.MarshalAuthorizedKey(key.PublicKey()))
	if err = os.WriteFile(pin, []byte(hosts), 0600); err != nil {
		t.Fatal(err)
	}
	handlers := sftp.InMemHandler()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(time.Minute))
				server, channels, reqs, err := ssh.NewServerConn(conn, cfg)
				if err != nil {
					return
				}
				defer server.Close()
				go ssh.DiscardRequests(reqs)
				for ch := range channels {
					if ch.ChannelType() != "session" {
						ch.Reject(ssh.UnknownChannelType, "unsupported")
						continue
					}
					stream, requests, err := ch.Accept()
					if err != nil {
						return
					}
					for req := range requests {
						var sub struct{ Name string }
						valid := req.Type == "subsystem" && ssh.Unmarshal(req.Payload, &sub) == nil && sub.Name == "sftp"
						req.Reply(valid, nil)
						if valid {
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
	profile, err := json.Marshal(map[string]any{"host": "127.0.0.1", "port": port, "username": "fixture", "directory": "/snapshots", "identity_file": id, "known_hosts": pin})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", "-B", "-m", "unittest", "test_scheduled.RealResticTest")
	cmd.Env = append(os.Environ(), "NAKPANEL_SFTP_TEST="+string(profile))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
}
