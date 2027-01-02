package web

import (
	"strings"

	"github.com/nakroteck/nakpanel/internal/types"
)

type settingsTool struct {
	Name, Description, URL, Keywords string
}
type settingsGroup struct {
	Name, Icon string
	Tools      []settingsTool
}

// Keep labels, destinations and search aliases together. A directory entry
// always has a destination, including tasks managed under a subscription.
func settingsGroups(actions DashboardActions) []settingsGroup {
	server := settingsGroup{"Server", "server", []settingsTool{
		{"Production readiness", "Check access, hosting plans, recovery, mail and external evidence", "/tools-settings/readiness", "monitoring secondary DNS backup SSL WordPress limits readiness incidents recovery drills production"},
		{"Server overview", "Host identity, date and time, CPU and memory", "/tools-settings/server", "hostname ntp timezone clock resource monitoring disk load"},
		{"Managed services", "Check, restart or stop a service", "/tools-settings/services", "systemd reload start service management fpm"},
		{"Server components", "Check dependencies and resolve missing tools", "/tools-settings/components", "health repair phpmyadmin composer wp-cli goaccess node.js nodejs python wordpress laravel php runtime application readiness acme ssl"},
		{"System updates", "Review packages and simulate updates", "/tools-settings/updates", "apt patch install security php maintenance"},
		{"Server logs", "Inspect recent system and service events", "/tools-settings/logs", "diagnostics journal"},
		{"Host operations", "Reboot or shut down this server", "/tools-settings/operations", "power restart shutdown"},
	}}
	web := settingsGroup{"Web & DNS", "globe", []settingsTool{
		{"IP addresses", "Shared defaults, dedicated subscriptions and website routing", "/tools-settings/dns#dns-addresses", "ipv4 ipv6 network allocation dual stack"},
		{"DNS settings", "Record templates, nameservers and zone changes", "/tools-settings/dns", "bind soa axfr sync transfer dnssec signing"},
		{"PHP runtimes", "Compare extensions and manage APCu", "/tools-settings/php", "inventory fpm cli opcache apcu versions 8.3 8.4 8.5 8.6"},
		{"Web server", "Inspect nginx in Managed services", "/tools-settings/services#service-web", "http hosting"},
		{"Web statistics", "Report schedule, retention and visitor privacy", "/tools-settings/web-statistics", "analytics goaccess"},
		{"Website applications", "Choose a website for WordPress, Laravel, native apps or staging", "/sites", "php laravel wordpress multisite archive restore network staging screenshot visual comparison git deployments workers node node.js python native zip dependencies vendor"},
		{"Domain readiness", "Choose a website to review DNS, SSL, mail, PHP, WordPress and backups", "/sites", "overview hosting readiness address ip certificate"},
		{"Scheduled tasks", "Choose a subscription to manage its tasks", "/subscriptions", "cron timers jobs"},
	}}
	security := settingsGroup{"Security", "shield", []settingsTool{
		{"Website request filtering", "Manage nginx rules and ModSecurity by plan", "/tools-settings/hosting-controls#filter", "OWASP CRS WAF web application firewall methods protection WordPress"},
		{"Website malware scans", "Scan website files and review recent alerts", "/tools-settings/security#malware", "ClamAV antivirus security threats"},
		{"Firewall & bans", "Review firewall rules and blocked addresses", "/tools-settings/security#firewall", "nftables fail2ban unban access"},
		{"SSH access", "Inspect the SSH port and login policy", "/tools-settings/security#ssh", "terminal shell sftp root"},
		{"SSL/TLS certificates", "Check website, mail and webmail certificates", "/certificates", "ssl tls acme https renewals imap smtp"},
		{"Account security", "Manage passkeys, two-factor authentication and active sessions", "/account/2fa", "2fa totp authenticator recovery codes devices"},
	}}
	mail := settingsGroup{"Mail & databases", "mail", []settingsTool{
		{"Mail server settings", "Delivery, SMTP relay and queue alerts", "/tools-settings/mail-server", "stalwart smarthost limits customer sending abuse pause diagnostics reverse dns ptr"},
		{"Mail queue & logs", "Inspect queued mail and delivery events", "/tools-settings/mail", "messages deferred retry journal"},
		{"Hosted PostgreSQL", "Check the customer database service and plan requirements", "/tools-settings/components#postgresql", "postgres postgres18 pgsql 5447 hosting database"},
		{"Website mail", "Choose a website to manage its mailboxes, aliases and forwarding", "/mail", "domain mail tenant autoresponders webmail"},
	}}
	if actions.CanUsePhase6 {
		mail.Tools = append(mail.Tools, settingsTool{"MariaDB administration", "Check databases and manage user access", "/tools-settings/databases", "mysql passwords roles database server"})
	}
	recovery := settingsGroup{"Recovery & activity", "archive", []settingsTool{
		{"Website backup rotation", "Set automatic retention for scheduled website backups", "/tools-settings/backups#rotation", "rotate expire cleanup storage slots service plans"},
		{"Incremental backups", "Manage scheduled website snapshots and recovery", "/tools-settings/backups#incremental", "restic sftp schedule restore"},
		{"Server backups & recovery", "Schedule encrypted copies of the whole server", "/tools-settings/backups", "disaster recovery restore sftp s3 archive storage"},
		{"Website backups & restore", "Download or restore a website recovery point", "/backups", "archives retention files"},
		{"Background tasks", "Track queued and running work", "/activity?tab=tasks", "jobs reconciliation repair drift"},
		{"Audit history", "Review completed tasks and account events", "/activity?tab=history", "audit log security activity"},
	}}
	provider := settingsGroup{"Provider settings", "layers", nil}
	if actions.CanManageQuotas {
		provider.Tools = append(provider.Tools, settingsTool{"Capacity & overselling", "Set disk and Valkey limits for subscriptions", "/tools-settings/capacity", "resources allocation quotas policy warn cap"},
			settingsTool{"Currency", "Choose the currency plan prices are shown in", "/tools-settings/currency", "money price plan dollar euro cedi pound"})
	}
	provider.Tools = append(provider.Tools,
		settingsTool{"Website migration", "Review Plesk and cPanel inventory and stage website files", "/tools-settings/migration", "import migration compatibility transfer"},
		settingsTool{"Extensions & API", "Review release channels, extensions and the provisioning API", "/tools-settings/extensions", "marketplace plugins whmcs billing monitor openapi rest channel update rollout publisher"},
		settingsTool{"Add website", "Create a website or application on a subscription", "/sites/new", "wordpress node.js python static html php laravel git"},
		settingsTool{"Add a domain without a website", "Use it for DNS, mail, forwarding or as an alias", "/sites/new?type=dns", "domain alias forwarding"},
		settingsTool{"Hosting controls", "Compare service permissions and security defaults by plan", "/tools-settings/hosting-controls", "customer subscription website domain application laravel postgresql nodejs node.js python wordpress toolkit multisite auto updates backups dnssec ssl wildcard tls filtering WAF migrations staging mail valkey git managed php scheduled tasks"},
		settingsTool{"Service plans", "Manage hosting packages and plan defaults", "/service-plans", "policy permissions hosting plans add-on reseller customer subscription domain website application limits"},
		settingsTool{"WordPress hosting plan", "Start a draft with Toolkit, a database and backups", "/service-plans/new?preset=wordpress", "wordpress starter php install wp-cli"},
		settingsTool{"Resellers", "Manage branding, delegated access and allocations", "/resellers", "providers sender address branding hostname accent reseller notification"},
		settingsTool{"Valkey cache", "Choose a subscription to manage its cache", "/subscriptions", "redis memory"},
	)
	return []settingsGroup{server, web, security, mail, recovery, provider}
}

func settingsFocusTrail(focus string) string {
	path := "/tools-settings/" + focus
	trail := "Tools & Settings"
	for _, group := range settingsGroups(DashboardActions{CanManageQuotas: true, CanUsePhase6: true}) {
		for _, tool := range group.Tools {
			if tool.URL == path {
				return group.Name
			}
			if trail == "Tools & Settings" && strings.HasPrefix(tool.URL, path+"#") {
				trail = group.Name
			}
		}
	}
	return trail
}

// SearchSettings finds server settings by the names and aliases shown in Tools &
// Settings, so the main search reaches them too.
func SearchSettings(query string, actions DashboardActions, limit int) []types.SearchResult {
	terms := strings.Fields(strings.ToLower(query))
	if len(terms) == 0 {
		return nil
	}
	var named, related []types.SearchResult
	for _, group := range settingsGroups(actions) {
		for _, tool := range group.Tools {
			if !strings.HasPrefix(tool.URL, "/tools-settings/") {
				continue // Other pages are already listed as pages.
			}
			result := types.SearchResult{Kind: "setting", Label: tool.Name, Detail: tool.Description, URL: tool.URL}
			if containsAll(strings.ToLower(tool.Name), terms) {
				named = append(named, result)
			} else if containsAll(strings.ToLower(tool.Name+" "+tool.Description+" "+tool.Keywords), terms) {
				related = append(related, result)
			}
		}
	}
	found := append(named, related...)
	return found[:min(limit, len(found))]
}

func containsAll(text string, terms []string) bool {
	for _, term := range terms {
		if !strings.Contains(text, term) {
			return false
		}
	}
	return true
}
