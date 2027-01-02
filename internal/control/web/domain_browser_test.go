package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

// This opt-in, loopback-only fixture renders production components without
// connecting a panel worker to a live database.
func TestDomainWorkspaceBrowserPreview(t *testing.T) {
	if os.Getenv("NAKPANEL_DOMAIN_UI_PREVIEW") != "1" {
		t.Skip("set NAKPANEL_DOMAIN_UI_PREVIEW=1 for browser QA")
	}
	data, actions := domainDesignFixture()
	data.Sites[0].LastSuccessfulWebsiteCheck = dashboard.NullableTime{
		Time: time.Date(2026, 11, 22, 18, 45, 16, 0, time.UTC), Valid: true,
	}
	actions.CanCreateDatabase, actions.CanIssueCertificate = true, true
	expiry := dashboard.NullableTime{Time: time.Now().Add(90 * 24 * time.Hour), Valid: true}
	data.Sites[0].TLSExpiresAt, data.Sites[0].TLSAutoRenew, data.Sites[0].TLSIssuer = expiry, true, "acme"
	data.Sites[0].Username, data.Sites[0].DocumentRoot = "nps3", "/home/nps3/domains/example.test/public_html"
	data.Sites[1].TLSLastError = "HTTP-01 validation returned HTTP 403. Check challenge routing and permissions."
	data.Sites = append(data.Sites, dashboard.Site{ID: 9, Domain: "example.net", SubscriptionID: 20, Status: "active", DesiredStatus: "active", PHPVersion: "8.5", TLSStatus: "active", TLSExpiresAt: expiry})
	data.Subscriptions[0].DiskMB, data.Subscriptions[0].DomainsUsed = 8192, 2
	data.SubscriptionServices.Accounts = []types.SubscriptionSystemAccount{{SubscriptionID: 20, EffectivePolicy: types.HostingPolicy{
		Permissions: types.HostingPermissionPolicy{Valkey: true},
		Resources:   types.HostingResourcePolicy{ValkeyMemoryMB: 64, CPUPercent: 50, MaxTasks: 128},
		Valkey:      types.HostingValkeyPolicy{Enabled: true, MemoryMB: 64, MaxClients: 32, IdleTimeoutSeconds: 300, CPUPercent: 25, ProcessLimit: 64},
	}}}
	data.SubscriptionServices.Valkey = []types.ValkeyInstance{{
		SubscriptionID: 20, DesiredState: "enabled", AppliedState: "running", ConvergenceStatus: "in_sync",
		SocketPath: "/run/nakpanel/valkey/sub-20/valkey.sock", CredentialSet: true, MemoryMB: 64,
		MaxClients: 32, IdleTimeoutSeconds: 300, CPUPercent: 25, ProcessLimit: 64,
	}}
	data.Subscriptions[0].AllowBackups = true
	data.Subscriptions[0].MaxBackups, data.Subscriptions[0].BackupStorageMB = 24, 4096
	data.Subscriptions[0].MaxDomainAliases = 2
	data.Subscriptions[0].MaxMailboxes = 10
	data.SubscriptionUsage = []types.SubscriptionUsage{{SubscriptionID: 20, DiskBytes: 1932735283, Complete: true, CollectedAt: time.Now()}}
	data.Phase6.DNSZones = []dashboard.DNSZone{{ID: 1, SiteID: 1, Domain: "example.test", Mode: "primary", Status: "active", Address: "192.0.2.1", Serial: 2026121201, TemplateRevision: 4, CurrentTemplateRevision: 4, DesiredRevision: 1, AppliedRevision: 1}}
	data.Phase6.DNSRecords = []types.DNSRecord{{ZoneID: 1, Host: "blog", Type: "A", Value: "192.0.2.1", TTL: 3600}}
	data.Sites[1].DNSZoneMode = "parent"
	stopped := make(chan struct{})
	var once sync.Once
	mux := http.NewServeMux()
	// Stateful local preview. No credentials are stored or forwarded.
	var backupMu sync.Mutex
	var hasKey, verified bool
	mux.HandleFunc("/tools-settings/backups/", func(w http.ResponseWriter, r *http.Request) {
		backupMu.Lock()
		defer backupMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		payload := map[string]any{"ok": true}
		switch r.URL.Path {
		case "/tools-settings/backups/status":
			payload["smtp_configured"] = true
			payload["key_present"] = hasKey
			payload["recovery_status"] = "Key required"
			payload["recovery_guidance"] = "Generate an archive key and save it offline before starting a backup."
			destination := map[string]any{"name": "nightly", "kind": "s3", "enabled": true, "schedule_cron": "0 2 * * *", "include_mail_data": true, "retention_count": 7, "retention_days": 30}
			if hasKey {
				payload["key_fingerprint"] = "fixture"
				payload["recovery_status"] = "Verification needed"
				payload["recovery_guidance"] = "Test the destination and run a backup."
			}
			if verified {
				at := "2026-12-12T02:00:00Z"
				destination["last_succeeded_at"] = at
				payload["recovery_status"] = "Remote copy verified"
				payload["recovery_guidance"] = "Readback passed for nightly. Keep the key separately and rehearse a fresh-host restore."
				payload["backups"] = []map[string]any{{"id": 1, "destination_name": "nightly", "status": "active", "archive_name": "nakpanel-fixture.nkbk", "size_bytes": 67108864, "verified_at": at, "created_at": at, "manifest": map[string]any{"mail_included": true, "stalwart_paused_ms": 210}}}
			}
			payload["destinations"] = []map[string]any{destination}
		case "/tools-settings/backups/key/init":
			if hasKey || r.Method != "POST" {
				w.WriteHeader(http.StatusConflict)
				payload["ok"] = false
				payload["error"] = "Key already generated."
			} else {
				hasKey = true
				payload["key"] = "fixture-key-for-local-browser-testing"
			}
		case "/tools-settings/backups/run":
			verified = hasKey && r.Method == "POST"
			payload["backup_id"] = 1
		case "/tools-settings/backups/destinations/test":
		case "/tools-settings/backups/destinations":
			w.WriteHeader(http.StatusPreconditionRequired)
			payload["ok"] = false
			payload["error"] = "Recent authentication required."
		default:
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(payload)
	})
	mux.Handle("/assets/", http.StripPrefix("/assets", StaticHandler()))
	mux.HandleFunc("/__stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			w.WriteHeader(405)
			return
		}
		once.Do(func() { close(stopped) })
		w.WriteHeader(204)
	})
	renderPage := func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/removal/preview") {
			p := types.SiteRemovalPreview{SiteID: 9, SubscriptionID: 20, Domain: "example.net", Kind: "website", Allowed: true, RequiresHostnameConfirmation: true, Snapshot: types.SiteRemovalSnapshot{Sites: []types.SiteRemovalSite{{SiteID: 9, Domain: "example.net"}, {SiteID: 10, Domain: "blog.example.net"}}, Databases: []types.SiteRemovalDatabase{{ID: 5, Name: "example_data", DeletionEligible: true}}, Backups: []types.SiteRemovalResource{{ID: 6}}}}
			var html bytes.Buffer
			if err := SiteRemovalPreviewContent(WorkspaceView{CSRFToken: "fixture"}, SiteRemovalView{Preview: &p}).Render(context.Background(), &html); err != nil {
				t.Error(err)
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(map[string]any{"ok": true, "state": "preview", "html": html.String()})
			return
		}
		view := WorkspaceView{DeploymentGuide: DeploymentGuide(r.URL.Query().Get("guide")), Route: "sites", CSRFToken: "fixture", Tab: r.URL.Query().Get("tab")}
		if view.Tab == "" {
			view.Tab = "overview"
		}
		parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
		if r.URL.Path == "/tools-settings/php" {
			view.Route, view.SettingsFocus = "tools-settings", "php"
			view.PHPRuntimeInventory = &types.RuntimeCapabilities{PHPVersions: []string{"8.6", "8.4"}, PHPRuntimes: []types.PHPRuntimeCapability{
				{Version: "8.6", FPMVersion: "8.6.1", SupportStatus: types.PHPSupportActive, Ready: true, CLIAvailable: true, FPMAvailable: true, FPMConfigValid: true, OPcacheAvailable: true, Extensions: append(types.HostingPHPExtensions(), "apcu"), FPMExtensions: append(types.HostingPHPExtensions(), "apcu")},
				{Version: "8.5", SupportStatus: types.PHPSupportActive, CLIAvailable: true, Extensions: []string{"curl", "dom"}, MissingExtensions: []string{"intl", "redis"}},
				{Version: "8.4", SupportStatus: types.PHPSupportActive, CLIAvailable: true, FPMAvailable: true, Ready: true, FPMConfigValid: true, OPcacheAvailable: true, Extensions: types.HostingPHPExtensions()},
				{Version: "8.3", SupportStatus: types.PHPSupportSecuritySupported, ValidationErrors: []string{"CLI check failed"}},
			}}
		} else if r.URL.Path == "/tools-settings/components" {
			view.Route, view.SettingsFocus = "tools-settings", "components"
			view.ComponentsChecked = time.Now()
			if r.URL.Query().Get("updates") == "check" {
				view.ComponentUpdates = NewComponentMaintenance(types.UpdateState{SecurityCount: 2, NormalCount: 3, RebootRequired: true, LastRefreshAt: time.Now().Add(-time.Hour), CheckedAt: time.Now()}, time.Now(), nil)
			}
			view.ServerPulseFresh = true
			view.ServerPulse = &types.ServerInventory{Services: []types.ManagedService{{ID: "web", DisplayName: "nginx", Available: true, ActiveState: "inactive"}, {ID: "panel", DisplayName: "Nakpanel", Available: true, ActiveState: "active"}, {ID: "time_sync", DisplayName: "Chrony", Available: true, ActiveState: "active"}}}
		} else if r.URL.Path == "/certificates" {
			view.Route = "certificates"
			view.ServiceTLS = types.ServiceTLSStatus{Mail: "mail.example.test", Webmail: "webmail.example.test", CheckedAt: time.Now(), MailExpiry: time.Now().AddDate(0, 2, 0), WebmailExpiry: time.Now().AddDate(0, 2, 0), IMAP: true, SMTPS: true, Submission: true, Login: true}
		} else if r.URL.Path == "/tools-settings/readiness" {
			view.Route, view.SettingsFocus = "tools-settings", "readiness"
		} else if r.URL.Path == "/tools-settings/dns" {
			view.Route, view.SettingsFocus = "tools-settings", "dns"
			view.DNSSettings.Template = types.DNSTemplateRevision{ID: 1, Revision: 2}
		} else if r.URL.Path == "/tools-settings/updates" {
			view.Route, view.SettingsFocus = "tools-settings", "updates"
		} else if r.URL.Path == "/tools-settings/backups" {
			view.Route = "tools-settings"
			view.SettingsFocus = "backups"
		} else if r.URL.Path == "/sites/new" {
			view.Route = "site-new"
			view.SiteCreateKind = r.URL.Query().Get("type")
		} else if len(parts) >= 2 && parts[0] == "sites" {
			view.DetailID, _ = strconv.ParseInt(parts[1], 10, 64)
			view.Route = "site-detail"
			if len(parts) > 2 {
				view.Tab = parts[2]
			}
		}
		actor := auth.SessionUser{Email: "admin@example.test", Role: auth.RoleAdmin}
		switch r.URL.Query().Get("role") {
		case "client":
			actor.Role = auth.RoleClient
		case "reseller":
			actor.Role = auth.RoleReseller
		}
		pageData, pageActions := data, actions
		if r.URL.Path == "/databases" {
			view.Route = "databases"
			pageData.Databases = []dashboard.Database{
				{ID: 61, SiteID: 1, SubscriptionID: 20, Name: "sample_app", User: "sample_login", Engine: "pgsql", Status: "active"},
				{ID: 62, SiteID: 7, SubscriptionID: 20, Name: "sample_blog", User: "blog_login", Engine: "mariadb", Status: "active"},
			}
		}
		if view.Route == "certificates" {
			pageData.Sites = append(append([]dashboard.Site(nil), data.Sites...), dashboard.Site{ID: 50, Domain: "paused.example.test", SubscriptionID: 20, Status: "suspended"})
		}
		if r.URL.Path == "/customers/88" {
			view.Route, view.DetailID = "customer-detail", 88
			pageData.Customers = []types.Customer{{ID: 88, DisplayName: "Example customer", Email: "owner@example.test", Status: "active"}}
			pageData.Subscriptions = append([]types.SubscriptionSummary(nil), data.Subscriptions...)
			pageData.Subscriptions[0].SubscriptionName = "Customer Services"
			pageData.Subscriptions[0].PlanName = "Business hosting"
		}
		if r.URL.Path == "/backups/1/files" {
			view.Route, view.DetailID = "backup-files", 20
			view.BackupFiles = &BackupFilesView{ID: 1, Domain: "example.test", Query: r.URL.Query().Get("q"), Version: strings.Repeat("a", 64), CreatedAt: time.Date(2026, 12, 19, 2, 0, 0, 0, time.UTC), DownloadLimit: 16 << 20, RestoreLimit: 16 << 20}
			view.BackupFiles.FromSubscription = r.URL.Query().Get("from") == "subscription"
			for _, file := range []BackupFileItem{{Path: "public/index.php", Size: 227}, {Path: "wp-content/uploads/" + strings.Repeat("x", 100) + ".jpg", Size: 21 << 20}} {
				if strings.Contains(file.Path, view.BackupFiles.Query) {
					view.BackupFiles.Files = append(view.BackupFiles.Files, file)
					view.BackupFiles.Total++
				}
			}
		}
		if r.URL.Path == "/backups" || r.URL.Path == "/subscriptions/20" {
			view.Route = "backups"
			if r.URL.Path == "/subscriptions/20" {
				view.Route, view.DetailID = "subscription-detail", 20
				view.IncrementalAdmin = actor.Role == auth.RoleAdmin
			}
			if r.URL.Query().Get("role") == "support" {
				view.SupportCustomerID, view.SupportCustomerName = 88, "Example customer"
			}
			pageActions.CanUsePhase6 = r.URL.Query().Get("readonly") != "1"
			pageData.Phase6.Backups = []dashboard.Backup{
				{ID: 1, SubscriptionID: 20, SiteID: 1, TargetName: "example.test", SizeBytes: 302},
				{ID: 2, SubscriptionID: 20, TargetName: "old.example.test", SizeBytes: 40 << 20},
				{ID: 3, SubscriptionID: 20, TargetName: "example.net", SizeBytes: 40 << 20},
				{ID: 4, SubscriptionID: 20, SiteID: 7, TargetName: "blog.example.test", SizeBytes: 12 << 20},
				{ID: 5, SubscriptionID: 20, SiteID: 1, TargetName: "example.test", Status: "failed"},
			}
			for i := range pageData.Phase6.Backups {
				backup := &pageData.Phase6.Backups[i]
				backup.CreatedAt = time.Date(2026, 12, 19-i, 2, 0, 0, 0, time.UTC)
				if backup.Status == "" {
					backup.Status, backup.ArchivePath = "active", "fixture"
				}
			}
			if r.URL.Query().Get("empty") == "1" {
				pageData.Phase6.Backups = nil
			}
		}
		if view.DeploymentGuide != "" || view.Tab == "logs" {
			pageData.SubscriptionServices.SitePolicies = []dashboard.SitePolicy{{SiteID: view.DetailID, EffectivePolicy: types.HostingPolicy{Permissions: types.HostingPermissionPolicy{Git: true, ManagedPHPDeployments: true, Logs: true, Valkey: true}}}}
		}
		if view.Tab == "databases" && r.URL.Query().Get("pgsql") == "1" {
			pageData.Subscriptions = append([]types.SubscriptionSummary(nil), data.Subscriptions...)
			pageData.Subscriptions[0].MaxDatabases = 8
			pageData.Capabilities.PostgreSQLAvailable = true
			pageData.SubscriptionServices.SitePolicies = []dashboard.SitePolicy{{SiteID: view.DetailID, EffectivePolicy: types.HostingPolicy{Permissions: types.HostingPermissionPolicy{Databases: true, PostgreSQL: true}}}}
			pageData.Databases = []dashboard.Database{{ID: 61, SiteID: view.DetailID, SubscriptionID: 20, Name: "sample_app", User: "sample_login", Engine: "pgsql", Status: "active"}}
		}
		if view.Tab == "mail" {
			view.MailView = r.URL.Query().Get("mail_view")
			pageData.Phase6.DNSZones = append([]dashboard.DNSZone(nil), data.Phase6.DNSZones...)
			pageData.Phase6.DNSZones[0].AppliedRevision = 0
			if r.URL.Query().Get("ready") == "1" {
				pageData.VerifiedWebmail = "webmail.provider.test"
				pageData.Phase6.DNSZones[0].AppliedRevision = 1
				view.DNSReplication = "Primary and secondary agree on serial 2026121201."
				view.DNSInSync = true
			}
			policy := types.HostingPolicy{}
			policy.Permissions.Mail = true
			policy.Mail.Enabled = true
			policy.Mail.Webmail = true
			policy.Resources.MaxMailboxes = 5
			pageData.SubscriptionServices.Accounts = []types.SubscriptionSystemAccount{{SubscriptionID: 20, EffectivePolicy: policy}}
			pageData.SubscriptionServices.MailDomains = []dashboard.MailDomain{{ID: 41, SubscriptionID: 20, SiteID: 1, Domain: "example.test", Enabled: true, EffectiveEnabled: true, DKIM: true, DMARCPolicy: "none", Status: "in_sync"}}
			pageData.SubscriptionServices.Mailboxes = []dashboard.Mailbox{{ID: 51, SubscriptionID: 20, MailDomainID: 41, Address: "admin@example.test", QuotaMB: 1024, Enabled: true}, {ID: 52, SubscriptionID: 20, MailDomainID: 41, Address: "notifications@example.test", QuotaMB: 1024, Enabled: true}}
			pageData.SubscriptionServices.MailAliases = []dashboard.MailAlias{{ID: 61, SubscriptionID: 20, MailDomainID: 41, Address: "sales@example.test", Destinations: "admin@example.test"}}
			pageData.SubscriptionServices.WebmailHosts = []dashboard.WebmailHost{{ID: 71, SubscriptionID: 20, SiteID: 1, Hostname: "webmail.example.test", Status: "active"}}
		}
		if view.Tab == "dns" {
			if id := r.URL.Query().Get("dns_run"); id != "" {
				if id == "12" && view.DetailID == 1 {
					view.DNSPreview = &types.DNSSyncRun{ID: 12, Scope: "zone", Status: "preview", PreviewToken: "fixture", TotalZones: 1, Items: []types.DNSSyncItem{{ZoneID: 1, OwnerSiteID: 1, Domain: "example.test", Outcome: "updated", UpdatedCount: 2, Detail: "Two address records will change."}}}
				} else {
					view.DNSPreviewUnavailable = true
				}
			}
			view.DNSInSync = true
			view.DNSReplication = "Primary and secondary agree on serial 2026121201."
			if r.URL.Query().Get("verify") == "public" {
				for _, resolver := range []string{"1.1.1.1", "8.8.8.8"} {
					view.DNSAnswers = append(view.DNSAnswers, DNSAnswer{Name: "example.test", Resolver: resolver, State: "Addresses match", Addresses: "192.0.2.1", Nameservers: "ns1.example.test, ns2.example.test", MX: "10 mail.example.test", MailPolicy: "SPF matches zone · DKIM (nak1) matches zone · DMARC matches zone"})
				}
			}
		}
		if _, err := r.Cookie("multi"); err == nil {
			other := data.Subscriptions[0]
			other.ID, other.SubscriptionName, other.AllowDNS, other.AllowTLS, other.MaxDomainAliases = 21, "Other plan", false, false, 0
			other.PHPAllowlist, other.DefaultPHPVersion = "8.5", "8.5"
			pageData.Capabilities.PHPVersions = []string{"8.4", "8.5"}
			pageData.Subscriptions = []types.SubscriptionSummary{data.Subscriptions[0], other}
			pageData.Sites = append([]dashboard.Site(nil), data.Sites...)
			pageData.Sites[2].SubscriptionID = 21
		}
		if view.Tab == "applications" && view.DetailID == 7 {
			pageData = phase30ApplicationData()
			workspace := phase30ManagedWorkspace()
			workspace.ActiveDeploymentID = 41
			workspace.ConvergenceStatus = "in_sync"
			pageData.Sites[0].Status, pageData.Sites[0].DesiredStatus, pageData.Sites[0].PHPVersion = "active", "active", workspace.Application.PHPVersion
			if r.URL.Query().Get("native") == "yes" {
				if r.URL.Query().Get("role") == "support" {
					view.SupportCustomerID = 88
				}
				workspace.NativeReserved = true
				workspace.Policy.Permissions.NodeJS = true
				workspace.Policy.Permissions.Python = true
				workspace.Application.HostingMode = types.PHPHostingModeClassic
				workspace.Policy.Resources = types.HostingResourcePolicy{CPUPercent: 100, MemoryMB: 512, MaxTasks: 64}
				if actor.Role == auth.RoleAdmin && view.SupportCustomerID == 0 {
					view.NativeApp = &types.NativeStatus{Enabled: true, Running: true, Healthy: true, Reserved: true, Revision: 123, ReleaseID: 1797664400892596, PreviousID: 1797664400235019, Runtime: "node"}
					if r.URL.Query().Get("limited") == "yes" {
						pageData.Subscriptions[0].PlanID = 5
						workspace.Policy.Resources.MemoryMB = 32
						view.NativeApp.Running = false
					}
				}
			}
			view.PHPApplication = &workspace
			view.ApplicationTab = r.URL.Query().Get("app_tab")
		}
		if r.URL.Path == "/sites/9/files" {
			view.Route = "site-files"
			view.FileDelivery = types.WebDelivery{Mode: "static"}
			view.FileManager = &FileManagerView{
				SiteID: 9, Domain: "example.net", Total: 1, Page: 1, PerPage: 50,
				Entries: []types.FileEntry{{
					Name: "index.html", Path: "index.html", Kind: types.FileKindFile,
					Editable: true, Downloadable: true, Renamable: true, Chmod: true, Deletable: true,
				}},
			}
		}
		if mode := r.URL.Query().Get("mode"); mode != "" {
			pageData.Sites = append([]dashboard.Site(nil), data.Sites...)
			pageData.Sites[2].Delivery = types.WebDelivery{Mode: mode, Target: "example.test"}
		}
		render := RoutedDashboardPage
		if r.Header.Get("X-Nakpanel-Fragment") == "main" {
			render = RoutedFragment
			view.KeepShell = r.Header.Get("X-Nakpanel-Keep-Shell") == "true"
			view.Target = r.Header.Get("X-Nakpanel-Target")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// Finish rendering before writing. Chrome can cancel speculative requests
		// during navigation, independently of the template render result.
		var body bytes.Buffer
		if err := render("Domains", actor, pageData, pageActions, view).Render(r.Context(), &body); err != nil {
			if errors.Is(err, context.Canceled) && r.Context().Err() == context.Canceled {
				return
			}
			t.Error(err)
			http.Error(w, "Render failed", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(body.Bytes())
	}
	mux.HandleFunc("/", renderPage)
	mux.HandleFunc("/tools-settings/backups", renderPage)
	server := httptest.NewServer(mux)
	defer server.Close()
	fmt.Println("DOMAIN_PREVIEW_URL=" + server.URL)
	select {
	case <-stopped:
	case <-time.After(30 * time.Minute):
		t.Fatal("preview timeout")
	}
}
