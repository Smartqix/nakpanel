package ops

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/nakroteck/nakpanel/internal/certificates"
	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/nakroteck/nakpanel/internal/types"
)

var errServiceTLSPending = errors.New("waiting for the configured mail service to start")

const serviceTLSRoot = "/etc/nakpanel/service-tls/acme"
const serviceChallengeRoot = "/var/lib/nakpanel-acme/services"
const serviceRoutePrefix = "# Managed by Nakpanel service TLS for "

type serviceCertificate struct {
	name, challenge, source, route string
	cert, key, service             string
	ports                          []int
	mail                           *MailProvisioner
	webmail                        *WebmailProvisioner
	issuer                         ACMEIssuer
	validator                      certificates.Validator
	tester                         NginxConfigTester
	reloader                       SiteServiceReloader
	probe                          func(context.Context, string, int) (*x509.Certificate, error)
}

func serviceTLSRoute(name string) string {
	return filepath.Join("/etc/nginx/conf.d", "nakpanel-service-"+name+".conf")
}

// StartServiceCertificates is called once before accepting tenant requests.
// Only the root-managed agent configuration can nominate service identities.
func StartServiceCertificates(ctx context.Context, registry *SiteIdentityRegistry, web *WebmailProvisioner, mail *MailProvisioner, issuer ACMEIssuer) error {
	if err := nativePlatform(); err != nil {
		return err
	}
	if web.tlsCertPath != "" || web.tlsKeyPath != "" || web.tlsHostname == web.mailTLSHostname {
		return errors.New("automatic service TLS requires distinct hostnames and no external webmail certificate paths")
	}
	names := []string{web.mailTLSHostname}
	if web.tlsHostname != "" {
		names = append(names, web.tlsHostname)
	}
	for _, name := range names {
		if site.ValidateDomain(name) != nil || net.ParseIP(name) != nil || name != site.NormalizeDomain(name) {
			return errors.New("automatic service TLS requires DNS hostnames")
		}
		binding, err := registry.readDomain(name)
		if (err != nil && !errors.Is(err, os.ErrNotExist)) || binding.ActiveID != 0 {
			return fmt.Errorf("service hostname %s is already reserved or unavailable", name)
		}
		for _, dir := range []string{web.availableDir, web.enabledDir} {
			if _, err = os.Lstat(filepath.Join(dir, name+".conf")); !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("existing virtual host for %s must be reviewed before enabling automatic service TLS", name)
			}
		}
	}
	if _, err := web.internalRuntime(); err != nil {
		return err
	}
	registry.serviceNames = names
	web.autoTLS = true
	var targets []serviceCertificate
	for _, name := range names {
		target := serviceCertificate{
			name: name, challenge: filepath.Join(serviceChallengeRoot, name), source: filepath.Join(serviceTLSRoot, name),
			route: serviceTLSRoute(name), issuer: issuer, tester: NewCommandNginxConfigTester(nil), reloader: web.reloader,
			probe: certificates.ProbeLocal, cert: mail.tlsCertPath, key: mail.tlsKeyPath, service: mail.service, ports: []int{993, 465, 587},
		}
		if name == web.tlsHostname {
			target.webmail = web
			target.cert, target.key = filepath.Join(target.source, "live.crt"), filepath.Join(target.source, "live.key")
			target.service, target.ports = "nginx", []int{443}
		} else {
			target.mail = mail
		}
		targets = append(targets, target)
	}
	go func() {
		// A DNS delay on one name must not increase the order rate on the other.
		due := make(map[string]time.Time)
		for ctx.Err() == nil {
			next := 6 * time.Hour
			for _, target := range targets {
				if delay := time.Until(due[target.name]); delay > 0 {
					next = min(next, delay)
					continue
				}
				timed, cancel := context.WithTimeout(ctx, 3*time.Minute)
				err := target.reconcile(timed)
				cancel()
				delay := 6 * time.Hour
				if err != nil {
					log.Printf("service TLS for %s: %v", target.name, err)
					if errors.Is(err, types.ErrACMEChallengePending) || errors.Is(err, errServiceTLSPending) {
						delay = 15 * time.Minute
					}
				}
				due[target.name] = time.Now().Add(delay)
				next = min(next, delay)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(next):
			}
		}
	}()
	return nil
}

func (s serviceCertificate) renderRoute(secure bool) (string, error) {
	header := serviceRoutePrefix + s.name + "\n"
	challenge := renderNginxACMEChallenge(SitePlan{ACMEWebroot: s.challenge})
	if secure && s.webmail != nil {
		runtime, err := s.webmail.internalRuntime()
		if err != nil {
			return "", err
		}
		req := types.ConfigureWebmailReq{Hostname: s.name, RoundcubeRoot: s.webmail.roundcubeRoot}
		return header + renderWebmailTLSNginxConfigWithSocket(req, s.cert, s.key, runtime.ManagedSocket, challenge), nil
	}
	return fmt.Sprintf("%sserver {\n    listen 80;\n    listen [::]:80;\n    server_name %s;\n%s    location / { return 404; }\n}\n", header, s.name, challenge), nil
}

// Leave a live TLS vhost serving throughout DNS delays and failed renewals.
func (s serviceCertificate) prepare(ctx context.Context) error {
	siteConfigMutationMu.Lock()
	defer siteConfigMutationMu.Unlock()
	if current, err := os.ReadFile(s.route); err == nil {
		if !bytes.HasPrefix(current, []byte(serviceRoutePrefix+s.name+"\n")) {
			return errors.New("refusing to replace unmanaged service route")
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	route, err := s.renderRoute(false)
	if err != nil {
		return err
	}
	if err = writeFileAtomic(s.route, []byte(route), 0644); err != nil {
		return err
	}
	if err = s.tester.TestNginxConfig(ctx); err == nil {
		err = s.reloader.ReloadService(ctx, "nginx")
	}
	if err != nil {
		return errors.Join(err, os.Remove(s.route))
	}
	return nil
}

func (s serviceCertificate) reconcile(ctx context.Context) error {
	if s.mail != nil && !s.mail.serviceActive(ctx) {
		return errServiceTLSPending
	}
	if err := nativeDirs(s.source, true); err != nil {
		return err
	}
	if err := nativeDirs(s.challenge, true); err != nil {
		return err
	}
	if err := s.prepare(ctx); err != nil {
		return err
	}
	candidate, err := s.candidate(ctx)
	if err != nil {
		return err
	}
	defer clear(candidate.PrivateKeyPEM)
	return s.activate(ctx, candidate)
}

// Keep the validated order separate from the live pair. Failed activation
// retries reuse it without consuming another order from the CA.
func (s serviceCertificate) candidate(ctx context.Context) (certificates.Result, error) {
	req := ACMEIssueRequest{Domain: s.name, Docroot: s.challenge, CertPath: filepath.Join(s.source, "fullchain.pem"), KeyPath: filepath.Join(s.source, "privkey.pem")}
	read := func() (certificates.Result, error) {
		cert, err := os.ReadFile(req.CertPath)
		if err != nil {
			return certificates.Result{}, err
		}
		key, err := os.ReadFile(req.KeyPath)
		if err != nil {
			return certificates.Result{}, err
		}
		defer clear(key)
		return s.validator.ValidateFullChain(s.name, cert, key)
	}
	if prior, err := read(); err == nil {
		window := min(30*24*time.Hour, prior.Leaf.NotAfter.Sub(prior.Leaf.NotBefore)/3)
		now := time.Now()
		if s.validator.Now != nil {
			now = s.validator.Now()
		}
		if prior.Leaf.NotAfter.After(now.Add(window)) {
			return prior, nil
		}
		clear(prior.PrivateKeyPEM)
	}
	if _, err := s.issuer.Issue(ctx, req); err != nil {
		return certificates.Result{}, err
	}
	return read()
}

func (s serviceCertificate) served(ctx context.Context, leaf *x509.Certificate) error {
	for _, port := range s.ports {
		current, err := s.probe(ctx, s.name, port)
		if err != nil || !leaf.Equal(current) {
			return fmt.Errorf("expected trusted certificate is not served on port %d", port)
		}
	}
	return nil
}

func (s serviceCertificate) activate(ctx context.Context, candidate certificates.Result) (err error) {
	mu := &mailConfigMutationMu
	if s.webmail != nil {
		mu = &siteConfigMutationMu
	}
	mu.Lock()
	defer mu.Unlock()
	if s.mail != nil && !s.mail.serviceActive(ctx) {
		return errServiceTLSPending
	}
	paths := []string{s.cert, s.key}
	payload := [][]byte{candidate.FullChainPEM, candidate.PrivateKeyPEM}
	if s.webmail != nil {
		route, err := s.renderRoute(true)
		if err != nil {
			return err
		}
		paths = append(paths, s.route)
		payload = append(payload, []byte(route))
	}
	snapshots, err := snapshotFiles(paths)
	if err != nil {
		return err
	}
	changed := false
	for i, snapshot := range snapshots {
		if snapshot.isSymlink {
			return errors.New("unsafe service certificate target")
		}
		changed = changed || !bytes.Equal(snapshot.data, payload[i])
	}
	if !changed && s.served(ctx, candidate.Leaf) == nil {
		if s.webmail != nil {
			return s.webmail.writeRoundcubeConfig()
		}
		return nil
	}
	defer func() {
		if err == nil {
			return
		}
		recoverCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err = errors.Join(err, restoreSnapshots(snapshots), s.reloader.ReloadService(recoverCtx, s.service))
	}()
	for i, path := range paths {
		if bytes.Equal(snapshots[i].data, payload[i]) {
			continue
		}
		mode := os.FileMode(0600)
		if path == s.route {
			mode = 0644
		}
		if err = writeFileAtomic(path, payload[i], mode); err != nil {
			return err
		}
	}
	if s.webmail != nil {
		if err = s.tester.TestNginxConfig(ctx); err != nil {
			return err
		}
	}
	if err = s.reloader.ReloadService(ctx, s.service); err != nil {
		return err
	}
	for attempt := 0; attempt < 15; attempt++ {
		if err = s.served(ctx, candidate.Leaf); err == nil {
			if s.webmail != nil {
				return s.webmail.writeRoundcubeConfig()
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
	return err
}
