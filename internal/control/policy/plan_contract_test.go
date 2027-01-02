package policy

import (
	"testing"

	"github.com/nakroteck/nakpanel/internal/types"
)

func TestPlanContractClassifiesEveryHostingPolicyLeaf(t *testing.T) {
	fields := PlanContractFields()
	if len(fields) < 80 {
		t.Fatalf("PlanContractFields returned %d fields, want the complete policy surface", len(fields))
	}
	seen := make(map[string]types.PlanEnforcementKind, len(fields))
	for _, field := range fields {
		if field.Path == "" || field.Label == "" || field.Enforcement == "" {
			t.Fatalf("incomplete contract field: %+v", field)
		}
		if _, duplicate := seen[field.Path]; duplicate {
			t.Fatalf("duplicate contract field %q", field.Path)
		}
		seen[field.Path] = field.Enforcement
	}
	for path, want := range map[string]types.PlanEnforcementKind{
		"resources.disk_mb":                   types.PlanEnforcementMeasuredLimit,
		"resources.max_sites":                 types.PlanEnforcementHardLimit,
		"permissions.mail":                    types.PlanEnforcementServicePermission,
		"permissions.php_settings":            types.PlanEnforcementManagementPermission,
		"php.default_version":                 types.PlanEnforcementCreationDefault,
		"mail.external_recipients_per_hour":   types.PlanEnforcementHardLimit,
		"mail.autoresponders":                 types.PlanEnforcementManagementPermission,
		"dns.dedicated_ip":                    types.PlanEnforcementServicePermission,
		"dns.dnssec":                          types.PlanEnforcementServicePermission,
		"permissions.managed_php_deployments": types.PlanEnforcementServicePermission,
		"resources.max_php_releases":          types.PlanEnforcementHardLimit,
	} {
		if got := seen[path]; got != want {
			t.Errorf("%s enforcement = %q, want %q", path, got, want)
		}
	}
}

func TestValidatePlanCapabilitiesReportsEveryBlockingRuntimeGap(t *testing.T) {
	policy := types.HostingPolicy{
		SchemaVersion: 3,
		Resources:     types.HostingResourcePolicy{DiskMB: 1024},
		Permissions: types.HostingPermissionPolicy{
			Hosting: true, Composer: true, ManagedPHPDeployments: true,
			Valkey: true,
		},
		PHP:    types.HostingPHPPolicy{DefaultVersion: "8.5", AllowedVersions: []string{"8.4", "8.5"}},
		Valkey: types.HostingValkeyPolicy{Enabled: true, MemoryMB: 64},
	}
	issues := ValidatePlanCapabilities(policy, types.RuntimeCapabilities{
		PHPVersions: []string{"8.4"},
	})
	got := make(map[string]bool)
	for _, issue := range issues {
		got[issue.Code] = issue.Blocking
	}
	for _, code := range []string{
		"php_default_unavailable", "php_version_unavailable", "disk_quota_unavailable",
		"composer_unavailable", "valkey_runtime_unavailable",
	} {
		if !got[code] {
			t.Errorf("missing blocking capability issue %q in %+v", code, issues)
		}
	}
}

func TestValidatePlanCapabilitiesAcceptsReadyProductionPHPPlan(t *testing.T) {
	policy := types.HostingPolicy{
		SchemaVersion: 3,
		Resources:     types.HostingResourcePolicy{DiskMB: 2048},
		Permissions: types.HostingPermissionPolicy{
			Hosting: true, Composer: true, ManagedPHPDeployments: true,
		},
		PHP: types.HostingPHPPolicy{DefaultVersion: "8.4", AllowedVersions: []string{"8.4", "8.5"}},
	}
	issues := ValidatePlanCapabilities(policy, types.RuntimeCapabilities{
		PHPVersions:       []string{"8.4", "8.5"},
		ComposerAvailable: true,
		DiskQuota:         true,
	})
	for _, issue := range issues {
		if issue.Blocking {
			t.Fatalf("ready plan produced blocking issue: %+v", issue)
		}
	}
}

func TestValidatePlanCapabilitiesAcceptsNativeValkey(t *testing.T) {
	policy := types.HostingPolicy{
		Permissions: types.HostingPermissionPolicy{Valkey: true},
		Valkey:      types.HostingValkeyPolicy{Enabled: true, MemoryMB: 64},
	}
	if issues := ValidatePlanCapabilities(policy, types.RuntimeCapabilities{ValkeyAvailable: true}); len(issues) != 0 {
		t.Fatalf("ready Valkey plan issues = %+v", issues)
	}
}

func TestValidatePlanCapabilitiesRequiresWordPressRuntime(t *testing.T) {
	policy := types.HostingPolicy{SchemaVersion: 4,
		Resources:   types.HostingResourcePolicy{MaxWordPressSites: 1, MaxSites: 1, MaxDatabases: 1, MaxDatabaseUsers: 1},
		Permissions: types.HostingPermissionPolicy{Hosting: true, Databases: true, WordPressToolkit: true},
	}
	issues := ValidatePlanCapabilities(policy, types.RuntimeCapabilities{})
	codes := map[string]bool{}
	for _, issue := range issues {
		codes[issue.Code] = issue.Blocking
	}
	if !codes["wp_cli_unavailable"] || !codes["wordpress_php_unavailable"] {
		t.Fatalf("WordPress readiness issues = %+v", issues)
	}
	if got := ValidatePlanCapabilities(policy, types.RuntimeCapabilities{WPCLIAvailable: true, PHPVersions: []string{"8.4"}}); len(got) != 0 {
		t.Fatalf("ready WordPress plan issues = %+v", got)
	}
}

func TestWordPressPlanCannotAdvertiseZeroInstallations(t *testing.T) {
	policy := types.HostingPolicy{SchemaVersion: 5,
		Resources:   types.HostingResourcePolicy{MaxSites: 1, MaxDatabases: 1, MaxDatabaseUsers: 1},
		Permissions: types.HostingPermissionPolicy{Hosting: true, Databases: true, WordPressToolkit: true}}
	capabilities := types.RuntimeCapabilities{WPCLIAvailable: true, PHPVersions: []string{"8.4"}}
	issues := ValidatePlanCapabilities(policy, capabilities)
	found := false
	for _, issue := range issues {
		if issue.Code == "wordpress_capacity_zero" && issue.Blocking &&
			issue.Field == "resources.max_wordpress_sites" {
			found = true
		}
	}
	if !found {
		t.Fatalf("zero-capacity WordPress plan accepted: %+v", issues)
	}
	for _, limit := range []int{5, -1} {
		policy.Resources.MaxWordPressSites = limit
		if got := ValidatePlanCapabilities(policy, capabilities); len(got) != 0 {
			t.Fatalf("valid WordPress capacity %d rejected: %+v", limit, got)
		}
	}
	policy.Permissions.WordPressToolkit = false
	policy.Resources.MaxWordPressSites = 0
	if got := ValidatePlanCapabilities(policy, capabilities); len(got) != 0 {
		t.Fatalf("disabled WordPress should allow zero: %+v", got)
	}
}

func TestOptionalHostingControls(t *testing.T) {
	var p types.HostingPolicy
	p.Permissions.PostgreSQL = true
	p.Permissions.WordPressMultisite = true
	p.Permissions.WAF = true
	gaps := map[string]bool{}
	for _, v := range ValidatePlanCapabilities(p, types.RuntimeCapabilities{}) {
		gaps[v.Code] = v.Blocking
	}
	for _, c := range []string{"hosting_postgresql_unavailable", "hosting_postgresql_capacity", "waf_unavailable", "multisite_requires_backups"} {
		if !gaps[c] {
			t.Error(c)
		}
	}
	p.Permissions.Hosting, p.Resources.MaxSites = true, 1
	p.Permissions.Databases = true
	p.Resources.MaxDatabases, p.Resources.MaxDatabaseUsers = 1, 1
	p.Permissions.WordPressToolkit, p.Permissions.Backups = true, true
	p.Resources.MaxWordPressSites = 1
	caps := types.RuntimeCapabilities{PostgreSQLAvailable: true, WAFAvailable: true, WPCLIAvailable: true, PHPVersions: []string{"8.5"}}
	if gaps := ValidatePlanCapabilities(p, caps); len(gaps) > 0 {
		t.Fatal(gaps)
	}
	base := Upgrade(testPolicy())
	site := base
	site.Web.RequestFilter = "waf"
	if Validate(site) == nil {
		t.Error("ungranted WAF accepted")
	}
	site.Permissions.WAF = true
	if ValidateSiteWithin(site, base) == nil {
		t.Error("site granted itself WAF")
	}
	base.Permissions.WAF = true
	if err := ValidateSiteWithin(site, base); err != nil {
		t.Fatal(err)
	}
	if ValidateSiteWithin(base, site) == nil {
		t.Error("weakened mandatory WAF")
	}
}

func TestMailSendingPolicyBounds(t *testing.T) {
	plan := Upgrade(testPolicy())
	plan.Mail.ExternalRecipientsPerHour = 50
	if err := Validate(plan); err != nil {
		t.Fatal(err)
	}
	for _, n := range []int{-1, 1000001} {
		candidate := plan
		candidate.Mail.ExternalRecipientsPerHour = n
		if Validate(candidate) == nil {
			t.Fatalf("accepted %d", n)
		}
	}
	candidate := plan
	candidate.Mail.ExternalRecipientsPerHour = 51
	if ValidateWithin(candidate, plan) == nil {
		t.Fatal("delegated plan exceeded limit")
	}
	if _, err := Resolve(plan, nil, []byte(`{"mail":{"external_recipients_per_hour":500}}`)); err == nil {
		t.Fatal("site can override customer limit")
	}
}

func TestAdditionalMailLimits(t *testing.T) {
	p := Upgrade(testPolicy())
	p.Mail.MailboxRecipientsPerHour = 10
	p.Mail.DomainRecipientsPerHour = 60
	if err := Validate(p); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"domain_recipients_per_hour", "mailbox_recipients_per_hour"} {
		if _, err := Resolve(p, nil, []byte(`{"mail":{"`+key+`":1000}}`)); err == nil {
			t.Fatal(key)
		}
	}
	child := p
	child.Mail.DomainRecipientsPerHour = 0
	if ValidateWithin(child, p) == nil {
		t.Fatal("removed domain ceiling")
	}
	child = p
	child.Mail.MailboxRecipientsPerHour = 11
	if ValidateWithin(child, p) == nil {
		t.Fatal("exceeded mailbox ceiling")
	}
}

func TestAutomaticUpdatePrerequisites(t *testing.T) {
	p := types.HostingPolicy{SchemaVersion: 5,
		Resources:   types.HostingResourcePolicy{MaxWordPressSites: 2, MaxSites: 2, MaxDatabases: 2, MaxDatabaseUsers: 2, MaxBackups: 1},
		Permissions: types.HostingPermissionPolicy{Hosting: true, Databases: true, WordPressToolkit: true, WordPressAutoUpdates: true, Backups: true},
		Backups:     types.HostingBackupPolicy{Enabled: true}}
	caps := types.RuntimeCapabilities{WPCLIAvailable: true, PHPVersions: []string{"8.4"}}
	found := map[string]bool{}
	for _, issue := range ValidatePlanCapabilities(p, caps) {
		found[issue.Code] = issue.Blocking
	}
	if !found["automatic_updates_require_staging"] || !found["automatic_updates_require_backups"] {
		t.Fatal(found)
	}
	p.Permissions.Staging = true
	p.Resources.BackupStorageMB = -1
	if issues := ValidatePlanCapabilities(p, caps); len(issues) > 0 {
		t.Fatal(issues)
	}
}
