package ops

import (
	"context"
	"crypto/x509"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/certificates"
	"github.com/nakroteck/nakpanel/internal/types"
)

type serviceTestIssuer struct {
	bundle certificates.Bundle
	orders int
	err    error
}

func (i *serviceTestIssuer) Issue(ctx context.Context, req ACMEIssueRequest) (ACMEIssueResult, error) {
	i.orders++
	if i.err != nil {
		return ACMEIssueResult{}, i.err
	}
	if err := writeFileAtomic(req.CertPath, i.bundle.CertificatePEM, 0644); err != nil {
		return ACMEIssueResult{}, err
	}
	return ACMEIssueResult{}, writeFileAtomic(req.KeyPath, i.bundle.PrivateKeyPEM, 0600)
}

func TestServiceTLSIssuanceActivationAndRenewal(t *testing.T) {
	name := "mail.provider.test"
	bundle, roots, now := trustedCustomBundle(t, name)
	root := t.TempDir()
	issuer := &serviceTestIssuer{bundle: bundle}
	reloader := &recordingReloader{}
	s := serviceCertificate{name: name, source: filepath.Join(root, "source"), route: filepath.Join(root, "mail.conf"), challenge: filepath.Join(root, "proofs"), cert: filepath.Join(root, "cert.pem"), key: filepath.Join(root, "key.pem"), service: "stalwart-mail.service", ports: []int{993, 465, 587}, issuer: issuer, reloader: reloader, tester: &fakeNginxTester{}, validator: certificates.Validator{Roots: roots, Now: func() time.Time { return now }}}
	ctx := context.Background()
	if err := s.prepare(ctx); err != nil {
		t.Fatal(err)
	}
	route, _ := os.ReadFile(s.route)
	if !strings.Contains(string(route), "alias "+s.challenge+"/.well-known/acme-challenge/") || !strings.Contains(string(route), "return 404;") || strings.Contains(string(route), "fastcgi_pass") {
		t.Fatal(string(route))
	}
	candidate, err := s.candidate(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]int{}
	s.probe = func(ctx context.Context, host string, port int) (*x509.Certificate, error) {
		if host != name {
			t.Fatal(host)
		}
		seen[port]++
		return candidate.Leaf, nil
	}
	for range 2 {
		if err := s.activate(ctx, candidate); err != nil {
			t.Fatal(err)
		}
		if _, err := s.candidate(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if issuer.orders != 1 || len(reloader.services) != 2 || reloader.services[1] != s.service || seen[993] != 2 || seen[465] != 2 || seen[587] != 2 {
		t.Fatalf("orders=%d reloads=%v probes=%v", issuer.orders, reloader.services, seen)
	}
	if stat, err := os.Stat(s.key); err != nil || stat.Mode().Perm() != 0600 {
		t.Fatal("private key permissions")
	}
	now = now.Add(8 * 24 * time.Hour)
	issuer.err = types.ErrACMEChallengePending
	if _, err := s.candidate(ctx); !errors.Is(err, types.ErrACMEChallengePending) || issuer.orders != 2 {
		t.Fatalf("renewal: %v (%d)", err, issuer.orders)
	}
	if data, _ := os.ReadFile(s.key); string(data) != string(bundle.PrivateKeyPEM) {
		t.Fatal("DNS failure changed live key")
	}
}

func TestWebmailServiceTLSChallengeAndRollback(t *testing.T) {
	name := "webmail.provider.test"
	root := t.TempDir()
	web := NewWebmailProvisioner(WebmailProvisionerOptions{MailTLSHostname: "mail.provider.test", TLSHostname: name, RoundcubeConfigPath: filepath.Join(root, "config.php"), DESKeyPath: filepath.Join(root, "key"), PHPGroup: "nakpanel-test-missing-group"})
	s := serviceCertificate{name: name, webmail: web, service: "nginx", ports: []int{443}, route: filepath.Join(root, "route"), cert: filepath.Join(root, "live.crt"), key: filepath.Join(root, "live.key"), challenge: filepath.Join(root, "challenge"), reloader: &recordingReloader{}, tester: &fakeNginxTester{}}
	cfg, err := s.renderRoute(true)
	if err != nil {
		t.Fatal(err)
	}
	for _, part := range []string{"location ^~ /.well-known/acme-challenge/", "location / { return 301 https://" + name, "listen 443 ssl;", "fastcgi_pass unix:/run/php/php8.5-fpm.sock;", "ssl_certificate " + s.cert} {
		if !strings.Contains(cfg, part) {
			t.Fatal(cfg)
		}
	}
	for _, path := range []string{s.route, s.cert, s.key} {
		if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.prepare(context.Background()); err == nil {
		t.Fatal("replaced unrecognized virtual host")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s.probe = func(context.Context, string, int) (*x509.Certificate, error) {
		cancel()
		return nil, errors.New("wrong certificate")
	}
	if err = s.activate(ctx, certificates.Result{FullChainPEM: []byte("candidate"), PrivateKeyPEM: []byte("new")}); err == nil {
		t.Fatal("bad activation accepted")
	}
	for _, path := range []string{s.route, s.cert, s.key} {
		if data, _ := os.ReadFile(path); string(data) != "old" {
			t.Fatal("failed to restore " + path)
		}
	}
	web.autoTLS = true
	result, err := web.ConfigureWebmail(context.Background(), types.ConfigureWebmailReq{Domain: "provider.test", Hostname: name, RoundcubeRoot: "/tenant"})
	if err != nil || result.ConfigPath != serviceTLSRoute(name) {
		t.Fatalf("shared route=%+v err=%v", result, err)
	}
	if _, err = web.ConfigureWebmail(context.Background(), types.ConfigureWebmailReq{Domain: "provider.test", Hostname: web.mailTLSHostname}); err == nil {
		t.Fatal("tenant replaced mail challenge")
	}
}

func TestServiceTLSReservedNameCannotBecomeTenantWebsite(t *testing.T) {
	r, id := registryFixture(t)
	r.serviceNames = []string{"mail.provider.test"}
	id.Domain = r.serviceNames[0]
	id.SiteID++
	if err := r.WithCreation(context.Background(), []types.SiteIdentity{id}, func(ctx context.Context) error { t.Fatal("service name claimed"); return nil }); err == nil {
		t.Fatal("reserved name accepted")
	}
}
