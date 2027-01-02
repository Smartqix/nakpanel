package policy

import (
	"reflect"
	"sort"
	"strings"
	"unicode"

	"github.com/nakroteck/nakpanel/internal/types"
)

// PlanContractFields is the authoritative classification of every value in a
// hosting-policy snapshot. Keeping this separate from the form makes it
// possible to audit whether a plan property is truly enforced before it is
// presented as a sellable feature.
func PlanContractFields() []types.PlanContractField {
	var paths []string
	collectPolicyPaths(reflect.TypeOf(types.HostingPolicy{}), "", &paths)
	fields := make([]types.PlanContractField, 0, len(paths))
	for _, path := range paths {
		fields = append(fields, types.PlanContractField{
			Path:        path,
			Label:       planFieldLabel(path),
			Enforcement: classifyPlanField(path),
			Description: planFieldDescription(path),
		})
	}
	sort.Slice(fields, func(i, j int) bool { return fields[i].Path < fields[j].Path })
	return fields
}

func collectPolicyPaths(t reflect.Type, prefix string, out *[]string) {
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		name := strings.Split(field.Tag.Get("json"), ",")[0]
		if name == "" || name == "-" {
			continue
		}
		path := name
		if prefix != "" {
			path = prefix + "." + name
		}
		if field.Type.Kind() == reflect.Struct {
			collectPolicyPaths(field.Type, path, out)
			continue
		}
		*out = append(*out, path)
	}
}

func classifyPlanField(path string) types.PlanEnforcementKind {
	if path == "resources.disk_mb" || path == "resources.traffic_mb" {
		return types.PlanEnforcementMeasuredLimit
	}
	if strings.HasPrefix(path, "resources.") {
		return types.PlanEnforcementHardLimit
	}
	if strings.HasPrefix(path, "permissions.") {
		switch strings.TrimPrefix(path, "permissions.") {
		case "ssh", "php_settings", "composer_code_execution", "web_statistics":
			return types.PlanEnforcementManagementPermission
		default:
			return types.PlanEnforcementServicePermission
		}
	}
	switch path {
	case "php.allowed_versions", "mail.enabled", "mail.dkim", "mail.webmail",
		"dns.dedicated_ip", "dns.dnssec", "dns.enabled", "access.ftps_enabled", "backups.enabled", "valkey.enabled":
		return types.PlanEnforcementServicePermission
	case "mail.external_recipients_per_hour", "mail.mailbox_recipients_per_hour", "mail.domain_recipients_per_hour":
		return types.PlanEnforcementHardLimit
	case "mail.autoresponders":
		return types.PlanEnforcementManagementPermission
	case "schema_version", "mail.catch_all",
		"backups.remote_target":
		return types.PlanEnforcementStoredOnly
	default:
		return types.PlanEnforcementCreationDefault
	}
}

func planFieldLabel(path string) string {
	part := path[strings.LastIndex(path, ".")+1:]
	words := strings.Fields(strings.ReplaceAll(part, "_", " "))
	for i, word := range words {
		runes := []rune(word)
		if len(runes) > 0 {
			runes[0] = unicode.ToUpper(runes[0])
		}
		words[i] = string(runes)
	}
	return strings.Join(words, " ")
}

func planFieldDescription(path string) string {
	if path == "mail.domain_recipients_per_hour" {
		return "Additional authenticated external recipient limit per domain. Zero uses the shared allowance."
	}
	if path == "mail.mailbox_recipients_per_hour" {
		return "Additional authenticated external recipient limit per mailbox. Zero uses the shared allowance."
	}
	if path == "mail.external_recipients_per_hour" {
		return "Authenticated SMTP submissions share a customer limit across mailboxes and domains. The lowest active mail plan limit applies."
	}
	switch classifyPlanField(path) {
	case types.PlanEnforcementHardLimit:
		return "Provisioning is blocked when current usage reaches this limit."
	case types.PlanEnforcementMeasuredLimit:
		return "Enforced only from a fresh and complete usage measurement."
	case types.PlanEnforcementServicePermission:
		return "Controls whether this service may be provisioned."
	case types.PlanEnforcementManagementPermission:
		return "Controls whether the customer may change this setting."
	case types.PlanEnforcementCreationDefault:
		return "Copied into desired configuration and subject to inheritance."
	default:
		return "Stored for compatibility; not currently enforced as a sellable entitlement."
	}
}

// WordPressDatabaseAllowed checks the two resources reserved by each new install.
// Usage is checked separately against the selected subscription.
func WordPressDatabaseAllowed(p types.HostingPolicy) bool {
	return p.Permissions.Databases && p.Resources.MaxDatabases != 0 && p.Resources.MaxDatabaseUsers != 0
}

// WordPressUpdateBackupsAllowed checks the plan capacity for a safety backup.
func WordPressUpdateBackupsAllowed(policy types.HostingPolicy) bool {
	return policy.Permissions.Backups && policy.Backups.Enabled && policy.Resources.MaxBackups != 0 && policy.Resources.BackupStorageMB != 0
}

// ValidatePlanCapabilities returns deterministic, user-safe readiness issues.
// It never probes the machine itself; callers provide the agent's signed
// runtime inventory so draft editing remains possible while activation fails
// closed when an enabled service cannot be delivered.
func ValidatePlanCapabilities(policy types.HostingPolicy, capabilities types.RuntimeCapabilities) []types.PlanCapabilityIssue {
	var issues []types.PlanCapabilityIssue
	if StatisticsEngine(policy.Logs) == "goaccess" && !capabilities.GoAccessAvailable {
		issues = append(issues, capabilityIssue("goaccess_unavailable", "logs.statistics_engine", "GoAccess is not available on this server."))
	}
	readyPHP := make(map[string]bool, len(capabilities.PHPVersions))
	for _, version := range capabilities.PHPVersions {
		readyPHP[strings.TrimSpace(version)] = true
	}
	if policy.Permissions.Hosting {
		if len(readyPHP) == 0 {
			issues = append(issues, capabilityIssue("php_inventory_unavailable", "php.allowed_versions", "No validated PHP-FPM runtime is available."))
		}
		defaultVersion := strings.TrimSpace(policy.PHP.DefaultVersion)
		if defaultVersion != "" && !readyPHP[defaultVersion] {
			issues = append(issues, capabilityIssue("php_default_unavailable", "php.default_version", "Default PHP "+defaultVersion+" is not ready on this server."))
		}
		for _, version := range policy.PHP.AllowedVersions {
			version = strings.TrimSpace(version)
			if version != "" && !readyPHP[version] {
				issues = append(issues, capabilityIssue("php_version_unavailable", "php.allowed_versions", "Allowed PHP "+version+" is not ready on this server."))
			}
		}
	}
	if policy.Resources.DiskMB > 0 && !capabilities.DiskQuota {
		issues = append(issues, capabilityIssue("disk_quota_unavailable", "resources.disk_mb", "Linux disk quotas are unavailable; the finite disk limit cannot be enforced."))
	}
	if (policy.Permissions.Composer || policy.Permissions.ManagedPHPDeployments) && !capabilities.ComposerAvailable {
		issues = append(issues, capabilityIssue("composer_unavailable", "permissions.composer", "Composer is unavailable; managed PHP deployment cannot be delivered."))
	}
	if (policy.Permissions.Valkey || policy.Valkey.Enabled) && !capabilities.ValkeyAvailable {
		issues = append(issues, capabilityIssue("valkey_runtime_unavailable", "permissions.valkey", "The native Valkey service is unavailable."))
	}
	if policy.Permissions.WordPressAutoUpdates {
		if !policy.Permissions.WordPressToolkit || !WordPressUpdateBackupsAllowed(policy) {
			issues = append(issues, capabilityIssue("automatic_updates_require_backups", "permissions.wordpress_auto_updates", "Automatic WordPress updates require WordPress Toolkit, backups, a backup slot and backup storage."))
		}
		if !policy.Permissions.Staging {
			issues = append(issues, capabilityIssue("automatic_updates_require_staging", "permissions.staging", "Enable Staging workflows under Application hosting to verify automatic WordPress updates."))
		}
	}
	if policy.Permissions.PostgreSQL {
		if !capabilities.PostgreSQLAvailable {
			issues = append(issues, capabilityIssue("hosting_postgresql_unavailable", "permissions.postgresql", "Set up the separate customer PostgreSQL cluster before granting access."))
		}
		if !policy.Permissions.Databases || policy.Resources.MaxDatabases == 0 || policy.Resources.MaxDatabaseUsers == 0 {
			issues = append(issues, capabilityIssue("hosting_postgresql_capacity", "resources.max_databases", "PostgreSQL requires database access and capacity for databases and users."))
		}
	}
	if (policy.Permissions.WAF || policy.Web.RequestFilter == "waf") && !capabilities.WAFAvailable {
		issues = append(issues, capabilityIssue("waf_unavailable", "permissions.waf", "Install the nginx ModSecurity module and OWASP Core Rule Set before enabling the firewall."))
	}
	if policy.Permissions.WordPressMultisite && (!policy.Permissions.WordPressToolkit || !policy.Permissions.Backups) {
		issues = append(issues, capabilityIssue("multisite_requires_backups", "permissions.wordpress_multisite", "WordPress network management requires WordPress Toolkit and backups."))
	}
	if policy.Permissions.IncrementalBackups && !policy.Permissions.Backups {
		issues = append(issues, capabilityIssue("incremental_requires_backups", "permissions.incremental_backups", "Incremental recovery requires backups."))
	}
	if policy.Permissions.NodeJS || policy.Permissions.Python {
		r := policy.Resources
		if !policy.Permissions.Hosting || r.CPUPercent == 0 || (r.MemoryMB >= 0 && r.MemoryMB < 64) || (r.MaxTasks >= 0 && r.MaxTasks < 8) {
			issues = append(issues, capabilityIssue("native_hosting_capacity", "resources.max_tasks", "Node.js and Python require web hosting, CPU, at least 64 MB of memory and 8 tasks, or unlimited limits."))
		}
	}
	if policy.Permissions.WordPressToolkit {
		if policy.Resources.MaxWordPressSites == 0 {
			issues = append(issues, capabilityIssue("wordpress_capacity_zero", "resources.max_wordpress_sites", "WordPress Toolkit is enabled but allows zero installations. Set a positive installation limit or Unlimited."))
		}
		if !policy.Permissions.Hosting || policy.Resources.MaxSites == 0 {
			issues = append(issues, capabilityIssue("wordpress_hosting_required", "permissions.hosting", "Enable web hosting and allow at least one website for WordPress."))
		}
		if !WordPressDatabaseAllowed(policy) {
			issues = append(issues, capabilityIssue("wordpress_database_capacity", "resources.max_databases", "WordPress needs a database and a database user. Increase both limits under Resources."))
		}
		if !capabilities.WPCLIAvailable {
			issues = append(issues, capabilityIssue("wp_cli_unavailable", "permissions.wordpress_toolkit", "WP-CLI is unavailable; WordPress Toolkit cannot be delivered."))
		}
		if len(readyPHP) == 0 {
			issues = append(issues, capabilityIssue("wordpress_php_unavailable", "permissions.wordpress_toolkit", "No validated PHP-FPM runtime is available for WordPress."))
		}
	}
	return dedupeCapabilityIssues(issues)
}

func capabilityIssue(code, field, message string) types.PlanCapabilityIssue {
	return types.PlanCapabilityIssue{Code: code, Field: field, Message: message, Blocking: true}
}

func dedupeCapabilityIssues(issues []types.PlanCapabilityIssue) []types.PlanCapabilityIssue {
	seen := make(map[string]bool, len(issues))
	out := make([]types.PlanCapabilityIssue, 0, len(issues))
	for _, issue := range issues {
		key := issue.Code + "\x00" + issue.Field + "\x00" + issue.Message
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, issue)
	}
	return out
}
