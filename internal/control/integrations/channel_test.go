package integrations

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSignedReleaseReview(t *testing.T) {
	now := time.Now().UTC()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	save := func(file string, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, file), b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	save("channel.pem", pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	save("host-id", []byte("test-1\n"))
	save("stable.minimum", []byte("12\n"))
	data := fmt.Sprintf(`{"schema":"nakpanel.channel.v1","channel":"stable","sequence":12,"rollout":100,"expires":"%s","version":"29.10.0","commit":"%s","archives":{"arm64":"%s"}}`, now.Add(time.Hour).Format(time.RFC3339), strings.Repeat("b", 40), strings.Repeat("a", 64))
	check := func(d, installed, want string) {
		t.Helper()
		sum := sha256.Sum256([]byte(d))
		sig, e := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
		if e != nil {
			t.Fatal(e)
		}
		save("stable.json", []byte(d))
		save("stable.json.sig", sig)
		result := reviewRelease(dir, "stable", installed, "arm64", now)
		if result.State != want {
			t.Fatalf("want %s, got %s", want, result.State)
		}
	}
	check(data, "29.9.0", "eligible")
	check(data, "29.10.0", "current")
	check(data, "29.11.0", "unavailable")
	check(strings.Replace(data, "100", "0", 1), "29.9.0", "held")
	for _, change := range [][2]string{{"stable", "candidate"}, {`"sequence":12`, `"sequence":11`}, {"arm64", "amd64"}, {`"rollout":100`, `"rollout":100,"rollout":100`}, {`"rollout":100`, `"rollout":null`}, {now.Add(time.Hour).Format(time.RFC3339), now.Add(-time.Hour).Format(time.RFC3339)}} {
		check(strings.Replace(data, change[0], change[1], 1), "29.9.0", "unavailable")
	}
	save("stable.json", []byte(data))
	if reviewRelease(dir, "stable", "29.9.0", "arm64", now).State != "unavailable" {
		t.Fatal("tampered metadata accepted")
	}
	if reviewRelease(dir, "off", "29.9.0", "arm64", now).State != "off" {
		t.Fatal("channel not disabled")
	}
}
func TestIntegrationPreferences(t *testing.T) {
	d := t.TempDir()
	if err := setIntegrationPreference(d, "../../bad"); err == nil {
		t.Fatal("accepted invalid preference")
	}
	for _, tc := range [][3]string{{"publisher-pause", "publisher", "paused"}, {"candidate", "channel", "candidate"}, {"publisher-resume", "publisher", "active"}, {"stable", "channel", "stable"}, {"off", "channel", "off"}} {
		if err := setIntegrationPreference(d, tc[0]); err != nil || preference(d, tc[1], "missing") != tc[2] {
			t.Fatalf("%v: %v", tc, err)
		}
	}
}
