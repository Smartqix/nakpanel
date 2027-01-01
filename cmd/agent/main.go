package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/nakroteck/nakpanel/internal/agent/ops"
	agentrpc "github.com/nakroteck/nakpanel/internal/agent/rpc"
	"github.com/nakroteck/nakpanel/internal/config"
	"github.com/nakroteck/nakpanel/internal/types"
)

func main() {
	internalPHPVersion, err := config.InternalPHPVersionFromEnv()
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	listener, err := listenUnix(config.AgentSocket, config.PanelUser)
	if err != nil {
		log.Fatalf("listen on agent socket: %v", err)
	}
	defer listener.Close()
	allowedUID, err := resolveAllowedPeerUID()
	if err != nil {
		log.Fatalf("resolve allowed panel uid: %v", err)
	}

	reloader := ops.NewSystemdReloader(ops.SystemdReloaderOptions{AllowedServices: []string{"nginx", "php8.1-fpm", "php8.2-fpm", "php8.3-fpm", "php8.4-fpm", "php8.5-fpm", "php8.6-fpm", "bind9", "named.service", "stalwart-mail.service"}})
	identityRegistry := ops.NewSiteIdentityRegistry("")
	if err := identityRegistry.Initialize(); err != nil {
		log.Fatalf("initialize website identity registry: %v", err)
	}
	siteDependencies := ops.NewSiteServiceDependencyReader(ops.SiteServiceDependencyOptions{
		Paths:     []string{os.Getenv("NAKPANEL_FTPS_TLS_CERT"), os.Getenv("NAKPANEL_FTPS_TLS_KEY"), os.Getenv("NAKPANEL_WEBMAIL_TLS_CERT"), os.Getenv("NAKPANEL_WEBMAIL_TLS_KEY"), os.Getenv("NAKPANEL_MAIL_TLS_CERT"), os.Getenv("NAKPANEL_MAIL_TLS_KEY"), "/etc/stalwart/tls/cert.pem", "/etc/stalwart/tls/key.pem", "/var/lib/nakpanel/tls/panel.crt", "/var/lib/nakpanel/tls/panel.key"},
		Hostnames: []string{os.Getenv("NAKPANEL_MAIL_TLS_HOSTNAME"), os.Getenv("NAKPANEL_WEBMAIL_TLS_HOSTNAME")},
	})
	siteProvisioner := ops.NewSiteProvisioner(ops.SiteProvisionerOptions{
		IdentityRegistry: identityRegistry,
		Paths:            ops.DefaultSitePathConfig(),
		UserManager:      ops.NewLinuxUserManager(ops.LinuxUserManagerOptions{}),
		OwnershipManager: ops.NewLinuxOwnershipManager(nil),
		DiskQuotaManager: ops.NewLinuxDiskQuotaManager(nil),
		Reloader:         reloader,
		NginxTester:      ops.NewCommandNginxConfigTester(nil),
		PHPTester:        ops.NewCommandPHPConfigTester(nil),
	})
	webmailProvisioner := ops.NewWebmailProvisioner(ops.WebmailProvisionerOptions{
		PHPFPMVersion: internalPHPVersion,
		Reloader:      reloader, MailTLSHostname: os.Getenv("NAKPANEL_MAIL_TLS_HOSTNAME"),
		TLSHostname: os.Getenv("NAKPANEL_WEBMAIL_TLS_HOSTNAME"), TLSCertPath: os.Getenv("NAKPANEL_WEBMAIL_TLS_CERT"), TLSKeyPath: os.Getenv("NAKPANEL_WEBMAIL_TLS_KEY"),
	})
	dnsProvisioner := ops.NewDNSProvisioner(ops.DNSProvisionerOptions{Reloader: reloader})
	usageCollector := ops.NewUsageCollector("/home", "/var/log/nginx", os.Getenv("NAKPANEL_MARIADB_DSN"), ops.WithACMEAvailability(true))
	fileManager := ops.NewFileManager(ops.FileManagerOptions{TransferDir: config.FileTransferDir, PanelUser: config.PanelUser})
	accountProvisioner := ops.NewSubscriptionAccountProvisioner(ops.SubscriptionAccountProvisionerOptions{
		UserManager:     ops.NewLinuxUserManager(ops.LinuxUserManagerOptions{}),
		Ownership:       ops.NewLinuxOwnershipManager(nil),
		DiskQuota:       ops.NewLinuxDiskQuotaManager(nil),
		SiteProvisioner: siteProvisioner,
	})
	mailProvisioner := ops.NewMailProvisioner(ops.MailProvisionerOptions{
		ManagementURL: os.Getenv("NAKPANEL_STALWART_URL"),
		Reloader:      reloader,
	})
	if os.Getenv("NAKPANEL_AUTO_SERVICE_TLS") == "true" {
		directory := os.Getenv("NAKPANEL_ACME_DIRECTORY_URL")
		serviceIssuer := ops.NewACMEHTTP01Issuer(ops.ACMEHTTP01IssuerOptions{
			DirectoryURL: directory, AllowPrivateChallenges: ops.IsLocalACMEDirectory(directory),
			AccountKeyPath: "/etc/nakpanel/service-tls/acme/account.key", Email: os.Getenv("NAKPANEL_ACME_EMAIL"),
		})
		if err := ops.StartServiceCertificates(ctx, identityRegistry, webmailProvisioner, mailProvisioner, serviceIssuer); err != nil {
			log.Printf("automatic service certificates disabled: %v", err)
		}
	}
	hostingToolkit := ops.NewHostingToolkitProvisioner(ops.HostingToolkitOptions{
		FTPSPublicAddress: os.Getenv("NAKPANEL_FTPS_PUBLIC_ADDRESS"),
		FTPSTLSCertPath:   os.Getenv("NAKPANEL_FTPS_TLS_CERT"),
		FTPSTLSKeyPath:    os.Getenv("NAKPANEL_FTPS_TLS_KEY"),
	})
	if err := hostingToolkit.RestoreValkeyRuntimeAccess(ctx); err != nil {
		log.Fatalf("restore subscription cache runtime access: %v", err)
	}
	phpApplications := ops.NewPHPApplicationProvisioner(ops.PHPApplicationProvisionerOptions{})
	wordpress := ops.NewWordPressProvisioner(ops.WordPressProvisionerOptions{
		DatabaseRemover: ops.NewLazyMariaDBWordPressRemover(os.Getenv("NAKPANEL_MARIADB_DSN")),
	})
	serverAdminInspector := ops.NewServerAdminInspector(ops.ServerAdminInspectorOptions{})
	managedOperations := ops.NewManagedOperations(ops.ManagedOperationsOptions{Services: serverAdminInspector})
	securityController := ops.NewServerSecurityController(ops.ServerSecurityControllerOptions{})
	go securityController.RunRecovery(ctx, func(err error) {
		log.Printf("recover staged server security policy: %v", err)
	})
	databaseAdministration := ops.NewMariaDBAdministration(os.Getenv("NAKPANEL_MARIADB_DSN"))
	siteTeardown := ops.NewSiteTeardownProvisioner(ops.SiteTeardownOptions{IdentityRegistry: identityRegistry, Dependencies: siteDependencies, Mail: mailProvisioner, DNS: dnsProvisioner, MariaDB: ops.NewLazyMariaDBEngine(os.Getenv("NAKPANEL_MARIADB_DSN"))})
	teardownProvisioner := ops.NewSubscriptionTeardownProvisioner(ops.SubscriptionTeardownOptions{HomeRoot: "/home", Paths: ops.DefaultSitePathConfig(), IdentityRegistry: identityRegistry, Services: siteTeardown})
	serverBackups := ops.NewServerBackupProvisioner(ops.ServerBackupProvisionerOptions{})
	fail2banController := ops.NewFail2BanController(ops.Fail2BanControllerOptions{})
	dispatcher := agentrpc.NewDispatcher(
		reloader,
		agentrpc.Options{
			SiteGuard:        identityRegistry,
			SiteTeardown:     siteTeardown,
			SiteDependencies: siteDependencies,
			AllowedServices:  []string{"nginx", "php8.1-fpm", "php8.2-fpm", "php8.3-fpm", "php8.4-fpm", "php8.5-fpm", "php8.6-fpm", "bind9", "named.service", "stalwart-mail.service"},
			SiteProvisioner:  siteProvisioner,
			DatabaseProvisioner: ops.NewDatabaseProvisioner(map[types.DBEngine]ops.DatabaseEngine{
				types.EnginePgSQL:   ops.HostingPostgreSQL{},
				types.EngineMariaDB: ops.NewLazyMariaDBEngine(os.Getenv("NAKPANEL_MARIADB_DSN")),
			}),
			CertificateProvisioner: ops.NewCertificateProvisioner(ops.CertificateProvisionerOptions{
				Paths:       ops.DefaultSitePathConfig(),
				Reloader:    reloader,
				NginxTester: ops.NewCommandNginxConfigTester(nil),
				ACMEIssuer: ops.NewACMEHTTP01Issuer(ops.ACMEHTTP01IssuerOptions{
					DirectoryURL:           os.Getenv("NAKPANEL_ACME_DIRECTORY_URL"),
					AllowPrivateChallenges: ops.IsLocalACMEDirectory(os.Getenv("NAKPANEL_ACME_DIRECTORY_URL")),
					AccountKeyPath:         os.Getenv("NAKPANEL_ACME_ACCOUNT_KEY"),
					Email:                  os.Getenv("NAKPANEL_ACME_EMAIL"),
				}),
			}),
			BackupProvisioner: ops.NewBackupProvisioner(ops.BackupProvisionerOptions{
				DatabaseDumper: ops.CommandDatabaseDumper{},
			}),
			DeleteBackupProvisioner: ops.NewDeleteBackupProvisioner(""),
			BackupDownloadReader:    ops.NewBackupDownloadReader(""),
			RestoreProvisioner: ops.NewRestoreProvisioner(ops.RestoreProvisionerOptions{
				DatabaseRestorer: ops.CommandDatabaseRestorer{},
				OwnershipManager: ops.NewLinuxOwnershipManager(nil),
			}),
			WebmailProvisioner: webmailProvisioner,
			DNSProvisioner:     dnsProvisioner,
			ReconciliationProvisioner: ops.NewReconciliationProvisioner(
				siteProvisioner,
				webmailProvisioner,
				dnsProvisioner,
				siteProvisioner,
				ops.CommandDatabaseDriftChecker{},
			),
			HostingStateProvisioner: siteProvisioner,
			UsageCollector:          usageCollector,
			SiteRuntimeProvisioner:  siteProvisioner,
			FileManager:             fileManager,
			SubscriptionAccounts:    accountProvisioner,
			Mail:                    mailProvisioner,
			MailImport:              ops.NewMailImportProvisioner("", ""),
			PHPApplications:         phpApplications,
			WordPress:               wordpress,
			WebStatistics:           ops.NewWebStatisticsGenerator(),
			SubscriptionTeardown:    teardownProvisioner,
			HostingToolkit:          hostingToolkit,
			ServerAdmin:             serverAdminInspector,
			ServiceController:       managedOperations,
			Journal:                 managedOperations,
			Updates:                 managedOperations,
			Security:                securityController,
			HostPower:               managedOperations,
			DatabaseAdmin:           databaseAdministration,
			ServerBackups:           serverBackups,
			Fail2Ban:                fail2banController,
		},
	)
	server := agentrpc.NewServer(dispatcher, agentrpc.WithAllowedPeerUID(allowedUID))

	go func() {
		<-ctx.Done()
		_ = listener.Close()
	}()

	log.Printf("nakpanel agent listening on unix socket %s", config.AgentSocket)
	if err := server.Serve(ctx, listener); err != nil {
		log.Fatalf("serve agent socket: %v", err)
	}
}

func resolveAllowedPeerUID() (uint32, error) {
	if raw := strings.TrimSpace(os.Getenv("NAKPANEL_AGENT_ALLOWED_UID")); raw != "" {
		uid, err := strconv.ParseUint(raw, 10, 32)
		if err != nil {
			return 0, fmt.Errorf("parse NAKPANEL_AGENT_ALLOWED_UID: %w", err)
		}
		return uint32(uid), nil
	}
	panelUser, err := user.Lookup(config.PanelUser)
	if err != nil {
		return 0, fmt.Errorf("lookup user %q: %w", config.PanelUser, err)
	}
	uid, err := strconv.ParseUint(panelUser.Uid, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("parse user id %q: %w", panelUser.Uid, err)
	}
	return uint32(uid), nil
}

func listenUnix(socketPath, groupName string) (net.Listener, error) {
	gid := -1
	if groupName != "" {
		group, err := user.LookupGroup(groupName)
		if err != nil {
			return nil, fmt.Errorf("lookup group %q: %w", groupName, err)
		}
		parsedGID, err := strconv.Atoi(group.Gid)
		if err != nil {
			return nil, fmt.Errorf("parse group id %q: %w", group.Gid, err)
		}
		gid = parsedGID
	}

	if err := os.MkdirAll(filepath.Dir(socketPath), 0o750); err != nil {
		return nil, fmt.Errorf("create socket directory: %w", err)
	}
	if gid >= 0 {
		if err := os.Chown(filepath.Dir(socketPath), 0, gid); err != nil {
			return nil, fmt.Errorf("chown socket directory: %w", err)
		}
	}
	if err := os.Chmod(filepath.Dir(socketPath), 0o750); err != nil {
		return nil, fmt.Errorf("chmod socket directory: %w", err)
	}
	if err := os.Remove(socketPath); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("remove stale socket: %w", err)
	}

	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, err
	}

	if err := os.Chmod(socketPath, 0o660); err != nil {
		_ = listener.Close()
		return nil, fmt.Errorf("chmod socket: %w", err)
	}

	if gid >= 0 {
		if err := os.Chown(socketPath, 0, gid); err != nil {
			_ = listener.Close()
			return nil, fmt.Errorf("chown socket: %w", err)
		}
	}

	return listener, nil
}
