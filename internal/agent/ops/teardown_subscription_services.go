package ops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/nakroteck/nakpanel/internal/types"
)

// validateServices checks every name the account has in shared services before
// anything is removed. It refuses an account the server itself depends on.
func (p *SubscriptionTeardownProvisioner) validateServices(ctx context.Context, req types.TeardownSubscriptionReq) error {
	if len(req.Domains)+len(req.Databases)+len(req.MailDomains)+len(req.Mailboxes)+len(req.WebmailHosts)+len(req.DNSZones) == 0 {
		return nil
	}
	if p.services == nil || (len(req.MailDomains)+len(req.Mailboxes) > 0 && p.services.options.Mail == nil) ||
		(len(req.DNSZones) > 0 && p.services.options.DNS == nil) || (len(req.Databases) > 0 && p.services.options.MariaDB == nil) {
		return errors.New("shared service cleanup is not configured")
	}
	for _, domain := range req.MailDomains {
		if site.ValidateDomain(domain) != nil || domain != site.NormalizeDomain(domain) {
			return errors.New("invalid account mail domain")
		}
	}
	for _, mailbox := range req.Mailboxes {
		local, domain, ok := strings.Cut(mailbox, "@")
		if !ok || !removalMailboxLocalRE.MatchString(local) || !slices.Contains(req.MailDomains, domain) {
			return errors.New("invalid account mailbox")
		}
	}
	for _, zone := range req.DNSZones {
		if !slices.Contains(req.Domains, zone) {
			return errors.New("DNS zone is outside the account")
		}
	}
	for _, host := range req.WebmailHosts {
		_, parent, _ := strings.Cut(host, ".")
		if site.ValidateDomain(host) != nil || !slices.Contains(req.Domains, parent) {
			return errors.New("webmail hostname is outside the account")
		}
	}
	return p.services.refuseServerDependencies(ctx, req.Domains, req.WebmailHosts)
}

// removeServices erases what the account has outside its home: mailboxes with
// their messages, signing keys, DNS zones, webmail routes, certificates, logs
// and reports. Every step can run again after an interruption.
func (p *SubscriptionTeardownProvisioner) removeServices(ctx context.Context, req types.TeardownSubscriptionReq) ([]string, error) {
	if p.services == nil {
		return nil, nil
	}
	opts := p.services.options
	removed := []string{}
	routes := []removalArtifact{}
	for _, host := range req.WebmailHosts {
		config := filepath.Join(opts.Paths.NginxAvailableDir, host+".conf")
		routes = append(routes, removalArtifact{root: opts.Paths.NginxAvailableDir, path: config},
			removalArtifact{root: opts.Paths.NginxEnabledDir, path: filepath.Join(opts.Paths.NginxEnabledDir, host+".conf"), expectedLink: config})
	}
	// Visitors keep reaching the old configuration until nginx reloads.
	if len(req.Domains)+len(routes) > 0 {
		if err := p.services.removeSharedFiles(ctx, routes); err != nil {
			return removed, err
		}
	}
	for _, zone := range req.DNSZones {
		if _, err := opts.DNS.ConfigureDNSZone(ctx, types.ConfigureDNSZoneReq{Domain: zone, Mode: "disabled", Serial: 1}); err != nil {
			return removed, fmt.Errorf("remove DNS zone %s: %w", zone, err)
		}
		removed = append(removed, "dns:"+zone)
	}
	for _, mailbox := range req.Mailboxes {
		if err := opts.Mail.removeMailboxPrincipal(ctx, mailbox); err != nil {
			return removed, fmt.Errorf("remove mailbox %s: %w", mailbox, err)
		}
		removed = append(removed, "mailbox:"+mailbox)
	}
	artifacts := []removalArtifact{}
	for _, domain := range req.MailDomains {
		artifacts = append(artifacts, removalArtifact{root: opts.Mail.dkimDir, path: filepath.Join(opts.Mail.dkimDir, domain), directory: true})
	}
	if len(req.SiteIDs) > 0 {
		snapshot := types.TeardownSiteReq{SubscriptionID: req.SubscriptionID}
		for index, id := range req.SiteIDs {
			snapshot.Snapshot.Sites = append(snapshot.Snapshot.Sites, types.SiteRemovalSite{SiteID: id, SubscriptionID: req.SubscriptionID, Username: req.Username, Domain: req.Domains[index], PHPVersion: p.teardownPHPVersions()[0]})
		}
		owned, err := p.services.removalArtifacts(snapshot)
		if err != nil {
			return removed, err
		}
		outsideHome := []string{opts.CertRoot, opts.StatisticsRoot, opts.Paths.NginxLogDir, opts.Paths.PHPFPMLogDir, opts.Paths.NginxCacheDir, opts.Paths.ACMEChallengeRoot}
		for _, artifact := range owned {
			if slices.Contains(outsideHome, artifact.root) {
				artifacts = append(artifacts, artifact)
			}
		}
	}
	for _, artifact := range artifacts {
		if err := validateRemovalArtifact(artifact); err != nil {
			return removed, err
		}
		remove := os.Remove
		if artifact.directory {
			remove = os.RemoveAll
		}
		if err := remove(artifact.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return removed, fmt.Errorf("remove account data outside its home: %w", err)
		}
	}
	return removed, nil
}

// removeAccountDatabase drops a database and its login, but only when the panel
// created them. A request that failed because the name was already taken leaves
// a record behind, and that name may belong to the server.
func (e *MariaDBEngine) removeAccountDatabase(ctx context.Context, subscriptionID int64, database types.TeardownDatabase) (bool, error) {
	if e.ownershipDir == "" {
		return false, errors.New("database ownership inspection is not configured")
	}
	if _, err := os.Lstat(filepath.Join(e.ownershipDir, siteRemovalID(database.ID)+".json")); errors.Is(err, os.ErrNotExist) {
		return false, nil
	} else if err != nil {
		return false, errors.New("database ownership cannot be inspected")
	}
	_, err := e.RemoveOwnedDatabase(ctx, subscriptionID, types.SiteRemovalDatabase{ID: database.ID, SubscriptionID: subscriptionID, Name: database.Name, Principal: database.Principal})
	return err == nil, err
}

// refuseServerDependencies protects names the panel, mail or DNS needs.
func (p *SiteTeardownProvisioner) refuseServerDependencies(ctx context.Context, domains, webmailHosts []string) error {
	if p.options.Dependencies == nil {
		return nil
	}
	dependencies, err := p.options.Dependencies.SiteServiceDependencies(ctx)
	if err != nil {
		return errors.New("server certificate dependencies cannot be verified")
	}
	for _, dependency := range dependencies {
		if slices.Contains(webmailHosts, dependency) {
			return errors.New("webmail is required by a server service")
		}
		for _, domain := range domains {
			if domain == dependency || strings.HasSuffix(dependency, "."+domain) {
				return errors.New("website is required by a server service")
			}
		}
	}
	return nil
}
