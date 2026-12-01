package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/operations"
	controlphpapp "github.com/nakroteck/nakpanel/internal/control/phpapp"
	controlquota "github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/control/webstatistics"
	controlwordpress "github.com/nakroteck/nakpanel/internal/control/wordpress"
	"github.com/nakroteck/nakpanel/internal/types"
)

type panelHostnameKey struct{}

func WithPanelHostname(ctx context.Context, host string) context.Context {
	host = strings.ToLower(strings.TrimSpace(host))
	if hostname, _, err := net.SplitHostPort(host); err == nil {
		host = hostname
	}
	host = strings.Trim(host, "[]")
	return context.WithValue(ctx, panelHostnameKey{}, host)
}

func panelHostname(ctx context.Context) string {
	if host, ok := ctx.Value(panelHostnameKey{}).(string); ok && host != "" {
		return host
	}
	return "Control panel"
}

type DashboardActions struct {
	CanCreateSite       bool
	CanUseWordPress     bool
	CanCreateDatabase   bool
	CanIssueCertificate bool
	CanUsePhase6        bool
	CanManageQuotas     bool
	CanUseFileManager   bool
}

type WorkspaceView struct {
	Operations           operations.Page
	OperationsQuick      operations.Page
	OperationsInbox      operations.Page
	OperationsError      string
	OperationsTab        string
	InstantNavDisabled   bool
	Fragment             bool
	SiteRemoval          *SiteRemovalView
	BackupRemoval        *BackupRemovalView
	BackupPage           int
	BackupHasMore        bool
	Route                string
	Title                string
	SiteCreateError      string
	SiteCreateDomain     string
	SiteCreateKind       string
	SiteCreateTitle      string
	SiteCreateEmail      string
	SiteCreated          *SiteCreationResult
	SiteCreateSSL        *bool
	SiteSetup            *types.SiteSetupStatus
	SiteSetupTimedOut    bool
	DetailID             int64
	ContainerID          int64
	SelectedSubscription int64
	SelectedMailDomain   int64
	CSRFToken            string
	TwoFactor            *TwoFactorView
	SupportCustomerID    int64
	SupportCustomerName  string
	PlanType             string
	PlanTab              string
	SearchQuery          string
	StatusFilter         string
	ProviderFilter       string
	CloneFrom            int64
	Tab                  string
	Drawer               string
	FileManager          *FileManagerView
	FileEditor           *FileEditorView
	MailSettings         types.MailSettingsView
	MailSettingsError    string
	MailView             string
	MailEditID           int64
	MailClient           types.MailClientProfile
	MailClientError      string
	MailClientAddress    string
	MailClientSiteID     int64
	DNSSettings          types.DNSTemplateView
	DNSSettingsError     string
	DNSPreview           *types.DNSSyncRun
	SettingsFocus        string
	LogSource            string
	ApplicationTab       string
	WordPressTab         string
	PHPApplication       *controlphpapp.Workspace
	WordPress            *controlwordpress.Workspace
	MailImports          *types.MailImportWorkspace
	WebStatistics        *webstatistics.Workspace
	StatisticsSettings   *webstatistics.Settings
	PHPRuntimeInventory  *types.RuntimeCapabilities

	DNSPreviewDomains     []types.DNSPreviewDomain
	DNSDomainPreview      *types.DNSDomainPreview
	DNSDomainPreviewError string
	KeepShell             bool
	Target                string
	ServerPulse           *types.ServerInventory
	ServerPulseFresh      bool
}

func setupStatusURL(status types.SiteSetupStatus, view WorkspaceView) string {
	if status.SiteID <= 0 {
		return ""
	}
	return workspacePath(view, "/sites/"+formatJobID(status.SiteID)+"/setup/status")
}

func setupStepLabel(state string) string {
	switch state {
	case "active", "in_sync":
		return "Done"
	case "failed":
		return "Failed"
	case "external":
		return "External DNS"
	case "missing":
		return "Needs attention"
	case "none", "not_requested":
		return "Not requested"
	default:
		return "Waiting"
	}
}

type SiteCreationResult struct {
	SetupURL      string
	SiteID        int64
	Domain        string
	Kind          string
	Redirect      string
	Message       string
	OperationID   int64
	Partial       bool
	AdminUser     string
	AdminPassword string
}

func creationSubscriptionTLS(subscriptions []types.SubscriptionSummary, selected int64) bool {
	if len(subscriptions) == 0 {
		return false
	}
	for _, subscription := range subscriptions {
		if subscription.ID == selected {
			return subscription.AllowTLS
		}
	}
	return subscriptions[0].AllowTLS
}
func creationSSLChecked(allowed, available bool, view WorkspaceView) bool {
	if !allowed || !available {
		return false
	}
	if view.SiteCreateSSL != nil {
		return *view.SiteCreateSSL
	}
	return true
}
func setupLabel(status types.SiteSetupStatus) string {
	if status.Kind == "subdomain" || status.ParentID > 0 {
		return "Subdomain"
	}
	return "Website"
}

type phpMutationGate struct {
	CanConfigure   bool
	CanDeploy      bool
	CanEnvironment bool
	CanWorkers     bool
	CanReconcile   bool
	Message        string
	WorkerMessage  string
}

func phpApplicationMutationGate(workspace controlphpapp.Workspace) phpMutationGate {
	state := phpMutationGate{}
	if strings.ToLower(strings.TrimSpace(workspace.Lifecycle.SubscriptionStatus)) != "active" {
		state.Message = "PHP application changes are unavailable while this subscription is not active."
		return state
	}
	if strings.ToLower(strings.TrimSpace(workspace.Lifecycle.CustomerStatus)) != "active" {
		state.Message = "PHP application changes are unavailable while the customer account is not active."
		return state
	}
	if !workspace.Lifecycle.ProviderActive {
		state.Message = "PHP application changes are unavailable while the owning provider is not active."
		return state
	}
	if strings.ToLower(strings.TrimSpace(workspace.Lifecycle.SiteStatus)) != "active" ||
		strings.ToLower(strings.TrimSpace(workspace.Application.DesiredState)) != "active" {
		state.Message = "PHP application changes are unavailable while this website is suspended."
		return state
	}
	if !workspace.Policy.Permissions.ManagedPHPDeployments || !workspace.Policy.Permissions.Git {
		state.Message = "Managed PHP deployments are disabled by this subscription plan."
		return state
	}
	if len(phpApplicationReadyRuntimes(workspace)) == 0 {
		state.Message = "No plan-allowed PHP runtime is ready on this server."
		return state
	}
	state.CanConfigure = true
	if workspace.Application.HostingMode != types.PHPHostingModeManaged {
		state.Message = "Deployment, environment, worker, and reconciliation actions require Managed Deployment."
		return state
	}
	if !workspace.Runtime.Ready {
		state.Message = "The selected PHP runtime is unavailable. Open Application settings and choose a ready runtime."
		return state
	}
	state.CanDeploy = true
	state.CanEnvironment = true
	state.CanReconcile = true
	if !workspace.Policy.Permissions.PHPWorkers {
		state.WorkerMessage = "PHP workers are disabled by this subscription plan."
	} else if workspace.ActiveDeploymentID == 0 {
		state.WorkerMessage = "Deploy the first healthy release before creating or changing workers."
	} else {
		state.CanWorkers = true
	}
	return state
}

func phpApplicationReadyRuntimes(workspace controlphpapp.Workspace) []types.PHPRuntimeCapability {
	allowed := make(map[string]struct{}, len(workspace.Policy.PHP.AllowedVersions))
	for _, version := range workspace.Policy.PHP.AllowedVersions {
		allowed[strings.TrimSpace(version)] = struct{}{}
	}
	var ready []types.PHPRuntimeCapability
	for _, runtime := range workspace.Capabilities.PHPRuntimes {
		if _, ok := allowed[runtime.Version]; ok && runtime.Ready {
			ready = append(ready, runtime)
		}
	}
	return ready
}

func siteLogSource(value string) types.SiteLogSource {
	source := types.SiteLogSource(strings.ToLower(strings.TrimSpace(value)))
	switch source {
	case types.SiteLogNginxAccess, types.SiteLogNginxError, types.SiteLogPHPFPM, types.SiteLogApplication, types.SiteLogTask, types.SiteLogPHPDeployment, types.SiteLogPHPWorker:
		return source
	default:
		return types.SiteLogNginxAccess
	}
}

func phpApplicationTab(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "overview", "deployment", "environment", "workers", "releases", "logs", "activity":
		return value
	default:
		return "overview"
	}
}

func phpApplicationTabURL(view WorkspaceView, siteID int64, tab string) templ.SafeURL {
	base := workspacePath(view, "/sites/"+formatJobID(siteID)+"/applications")
	if tab == "overview" {
		return templ.SafeURL(base)
	}
	return templ.SafeURL(base + "?app_tab=" + url.QueryEscape(phpApplicationTab(tab)))
}

func phpApplicationTabClass(view WorkspaceView, tab string) string {
	if phpApplicationTab(view.ApplicationTab) == tab {
		return "is-active"
	}
	return ""
}

func phpApplicationAriaCurrent(view WorkspaceView, tab string) string {
	return ariaCurrent(phpApplicationTabClass(view, tab))
}

func phpHostingModeLabel(mode types.PHPHostingMode) string {
	if mode == types.PHPHostingModeManaged {
		return "Managed Deployment"
	}
	return "Classic Hosting"
}

func phpSupportLabel(status types.PHPSupportStatus) string {
	switch status {
	case types.PHPSupportActive:
		return "Active support"
	case types.PHPSupportSecuritySupported:
		return "Security support only"
	default:
		return "Unsupported"
	}
}

func phpRuntimeRecommendation(runtime types.PHPRuntimeCapability) string {
	switch runtime.Version {
	case "8.4":
		return "Recommended default"
	case "8.5":
		return "Available when healthy"
	case "8.3":
		return "Migration compatibility"
	default:
		return "Detected runtime"
	}
}

func phpRuntimeState(runtime types.PHPRuntimeCapability) string {
	if runtime.Ready {
		return "ready"
	}
	return "unavailable"
}

func phpDeploymentRollbackEligible(deployment types.PHPDeployment, activeID int64) bool {
	if deployment.ID <= 0 || deployment.ID == activeID || deployment.ResolvedRevision == "" {
		return false
	}
	return deployment.Status == "healthy" || deployment.Status == "retired"
}

func phpDeploymentMarker(deployment types.PHPDeployment, activeID, previousID int64) string {
	if deployment.ID == activeID {
		return "Active"
	}
	if deployment.ID == previousID {
		return "Previous"
	}
	return "Retained"
}

func phpWorkerArguments(arguments []string) string {
	if len(arguments) == 0 {
		return "No arguments"
	}
	return strings.Join(arguments, " ")
}

func phpWorkerArgumentsTextarea(arguments []string) string { return strings.Join(arguments, "\n") }

func phpSharedPaths(paths []string) string {
	if len(paths) == 0 {
		return "None"
	}
	return strings.Join(paths, ", ")
}

func phpEnvironmentKind(item types.PHPEnvironmentVariable) string {
	if item.SecretID > 0 {
		return "Write-only secret"
	}
	return "Plain value"
}

func phpReleaseLimit(workspace controlphpapp.Workspace) string {
	return formatPlanLimit(workspace.Policy.Resources.MaxPHPReleases)
}

func phpWorkerLimit(workspace controlphpapp.Workspace) string {
	return formatPlanLimit(workspace.Policy.Resources.MaxPHPWorkers)
}

func gitRepositoryAvailable(items []types.GitRepository, siteID int64) bool {
	_, ok := gitForSite(items, siteID)
	return ok
}

func phpToolStatus(available bool, version string) string {
	if !available {
		return "Unavailable"
	}
	if strings.TrimSpace(version) == "" {
		return "Available"
	}
	return version
}

func phpExtensionList(items []string) string {
	if len(items) == 0 {
		return "No extensions reported"
	}
	return strings.Join(items, ", ")
}

func phpMissingExtensionList(items []string) string {
	if len(items) == 0 {
		return "None"
	}
	return strings.Join(items, ", ")
}

func phpMissingExtensionClass(items []string) string {
	if len(items) > 0 {
		return "is-missing"
	}
	return ""
}

func phpRepositoryLabel(items []types.GitRepository, repositoryID int64) string {
	for _, item := range items {
		if item.ID == repositoryID {
			return phpGitOption(item)
		}
	}
	return "Repository unavailable"
}

func phpGitOption(item types.GitRepository) string {
	label := item.Branch
	if item.RemoteURL != "" {
		label = item.RemoteURL + " · " + item.Branch
	}
	return label
}

func phpComposerLabel(spec types.PHPComposerSpec) string {
	if !spec.Install {
		return "No dependency installation"
	}
	if spec.AllowScripts || spec.AllowPlugins {
		return "Install with explicitly allowed code execution"
	}
	return "Install without scripts or plugins"
}

func latestPHPDeployment(items []types.PHPDeployment) (types.PHPDeployment, bool) {
	if len(items) == 0 {
		return types.PHPDeployment{}, false
	}
	return items[0], true
}

func phpWorkerProcessCount(items []types.PHPWorker) int {
	total := 0
	for _, item := range items {
		if item.DesiredState == "running" {
			total += item.Processes
		}
	}
	return total
}

func phpWorkerOppositeState(state string) string {
	if state == "running" {
		return "stopped"
	}
	return "running"
}

func phpWorkerStateAction(state string) string {
	if state == "running" {
		return "Stop"
	}
	return "Start"
}

func phpDefaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func phpSharedPathsTextarea(paths []string) string { return strings.Join(paths, "\n") }

func phpRetentionValue(value int) string {
	if value <= 0 {
		return "3"
	}
	return strconv.Itoa(value)
}

// TwoFactorView drives the account 2FA enrollment/status page.
type TwoFactorView struct {
	CSRFToken      string
	Enrolled       bool
	Pending        bool
	Secret         string
	OTPAuthURI     string
	QRDataURI      string
	RecoveryCodes  []string
	RecoveryUnused int
	RecentAuth     bool
	Error          string
}

type FileManagerView struct {
	SiteID         int64
	Domain         string
	Username       string
	Path           string
	Entries        []types.FileEntry
	Directories    []types.FileEntry
	Total          int
	Page           int
	PerPage        int
	Query          string
	Sort           string
	Order          string
	UploadMaxBytes int64
	Error          string
}

type FileEditorView struct {
	SiteID   int64
	Domain   string
	Path     string
	Name     string
	Content  string
	SHA256   string
	Mode     uint32
	ReadOnly bool
}

func databasesForSite(items []dashboard.Database, siteID int64) []dashboard.Database {
	result := make([]dashboard.Database, 0)
	for _, item := range items {
		if item.SiteID == siteID {
			result = append(result, item)
		}
	}
	return result
}

func backupsForSite(items []dashboard.Backup, siteID int64) []dashboard.Backup {
	result := make([]dashboard.Backup, 0)
	for _, item := range items {
		if item.SiteID == siteID {
			result = append(result, item)
		}
	}
	return result
}

func dnsZoneForSite(items []dashboard.DNSZone, siteID int64) (dashboard.DNSZone, bool) {
	for _, item := range items {
		if item.SiteID == siteID {
			return item, true
		}
	}
	return dashboard.DNSZone{}, false
}

func dnsZoneForSiteWorkspace(zones []dashboard.DNSZone, records []types.DNSRecord, site dashboard.Site) (dashboard.DNSZone, bool) {
	siteID := site.ID
	if site.DNSZoneMode == "parent" && site.ParentSiteID > 0 {
		for _, zone := range zones {
			if zone.SiteID == site.ParentSiteID && zone.Mode != "disabled" {
				return zone, true
			}
		}
	}
	for _, record := range records {
		if record.OwnerSiteID != siteID {
			continue
		}
		for _, zone := range zones {
			if zone.ID == record.ZoneID && zone.SiteID != siteID && zone.Mode != "disabled" {
				return zone, true
			}
		}
	}
	if zone, ok := dnsZoneForSite(zones, siteID); ok {
		return zone, true
	}
	for _, record := range records {
		if record.OwnerSiteID != siteID {
			continue
		}
		for _, zone := range zones {
			if zone.ID == record.ZoneID && zone.Mode != "disabled" {
				return zone, true
			}
		}
	}
	return dashboard.DNSZone{}, false
}

func subdomainDNSState(site dashboard.Site, zone dashboard.DNSZone, hasZone bool, records []types.DNSRecord) string {
	if !hasZone || zone.Mode != "primary" {
		return "external"
	}
	if zone.Status == "failed" {
		return "failed"
	}
	host := "@"
	if zone.Domain != site.Domain {
		host = strings.TrimSuffix(site.Domain, "."+zone.Domain)
		if host == site.Domain || host == "" {
			return "missing"
		}
	}
	for _, record := range records {
		if record.ZoneID == zone.ID && record.Host == host && record.Type == "A" && record.Value == zone.Address {
			return zone.Status
		}
	}
	return "missing"
}

func subdomainParentDNSAddress(zones []dashboard.DNSZone, site dashboard.Site) string {
	if zone, ok := dnsZoneForSite(zones, site.ParentSiteID); ok {
		return zone.Address
	}
	return ""
}

func dnsRecordsForZone(items []types.DNSRecord, zoneID int64) []types.DNSRecord {
	result := make([]types.DNSRecord, 0)
	for _, item := range items {
		if item.ZoneID == zoneID {
			result = append(result, item)
		}
	}
	return result
}

func dnsRecordsForSiteZone(items []types.DNSRecord, zone dashboard.DNSZone, siteID int64) []types.DNSRecord {
	result := make([]types.DNSRecord, 0)
	for _, item := range items {
		if item.ZoneID != zone.ID {
			continue
		}
		if zone.SiteID == siteID || item.OwnerSiteID == 0 || item.OwnerSiteID == siteID {
			result = append(result, item)
		}
	}
	return result
}

func dnsZoneRelationship(zone dashboard.DNSZone, siteID int64) string {
	if zone.SiteID != siteID {
		return "Parent zone"
	}
	if zone.ParentZoneID > 0 {
		return "Separate subdomain zone"
	}
	return "Authoritative zone"
}

func dnsRecordOrigin(record types.DNSRecord) string {
	if record.Origin == "template" && record.LocallyModified {
		return "local override"
	}
	if record.Origin == "" {
		return "custom"
	}
	if record.Origin == "system" {
		return "Service-managed"
	}
	return record.Origin
}

func dnsTemplateSyncLabel(zone dashboard.DNSZone) string {
	if zone.Status == "failed" {
		return "DNS update failed"
	}
	if zone.Status == "pending" || zone.AppliedRevision < zone.DesiredRevision {
		return "Applying changes"
	}
	if zone.CurrentTemplateRevision > zone.TemplateRevision || zone.TemplateStatus == "out_of_sync" {
		return "Update available"
	}
	if zone.Mode == "disabled" {
		return "DNS disabled"
	}
	return "Up to date"
}

func dnsLocalRecordLabel(records []types.DNSRecord) string {
	count := 0
	for _, record := range records {
		if record.Origin == "custom" || record.Origin == "" || record.LocallyModified {
			count++
		}
	}
	if count == 1 {
		return "1 local record"
	}
	return fmt.Sprintf("%d local records", count)
}

func dnsRecordValue(record types.DNSRecord) string {
	switch record.Type {
	case "MX":
		return fmt.Sprintf("%d %s", record.Priority, record.Value)
	case "SRV":
		return fmt.Sprintf("%d %d %d %s", record.Priority, record.Weight, record.Port, record.Value)
	default:
		return record.Value
	}
}

func dnsDisplayHost(record types.DNSRecord, zone dashboard.DNSZone, siteDomain string) string {
	if zone.Domain == siteDomain {
		return record.Host
	}
	label := strings.TrimSuffix(siteDomain, "."+zone.Domain)
	if record.Host == label {
		return "@"
	}
	if strings.HasSuffix(record.Host, "."+label) {
		return strings.TrimSuffix(record.Host, "."+label)
	}
	return record.Host
}

func dnsRecordEditable(record types.DNSRecord) bool {
	return record.Origin != "system"
}

func dnsSettingsDefaultTab(view WorkspaceView) string {
	if view.DNSSettings.Preview != nil {
		return "sync"
	}
	return "records"
}

func dnsSyncCount(run *types.DNSSyncRun, field string) int {
	if run == nil {
		return 0
	}
	total := 0
	for _, item := range run.Items {
		switch field {
		case "added":
			total += item.AddedCount
		case "updated":
			total += item.UpdatedCount
		case "removed":
			total += item.RemovedCount
		case "preserved":
			total += item.OverrideCount
		case "conflicts":
			total += item.ConflictCount
		case "adopted":
			total += item.AdoptedCount
		}
	}
	return total
}

func dnsRecordCountLabel(count int) string {
	if count == 1 {
		return "1 record"
	}
	return fmt.Sprintf("%d records", count)
}

func joinLines(values []string) string {
	return strings.Join(values, "\n")
}

func subscriptionForSite(items []types.SubscriptionSummary, site dashboard.Site) (types.SubscriptionSummary, bool) {
	return subscriptionByID(items, site.SubscriptionID)
}

func domainTabActive(current, candidate string) string {
	if current == candidate || current == "mail-imports" && candidate == "mail" {
		return "is-active"
	}
	return ""
}

func domainMoreActive(current string) string {
	switch current {
	case "files", "access", "databases", "backups", "logs", "scheduled-tasks", "statistics", "git", "applications", "wordpress", "containers", "staging", "redis":
		return "is-active"
	default:
		return ""
	}
}

func domainHostingActive(current string) string {
	if current == "hosting" || current == "web-server" {
		return "is-active"
	}
	return ""
}

func domainToolLabel(current string) string {
	switch current {
	case "mail-imports":
		return "Mail imports"
	case "files":
		return "File Manager"
	case "access":
		return "Access"
	case "databases":
		return "Databases"
	case "backups":
		return "Backups"
	case "logs":
		return "Logs"
	case "scheduled-tasks":
		return "Scheduled Tasks"
	case "statistics":
		return "Statistics"
	case "git":
		return "Git"
	case "applications":
		return "Applications"
	case "wordpress":
		return "WordPress"
	case "containers":
		return "Containers"
	case "staging":
		return "Staging"
	case "redis":
		return "Cache"
	default:
		return "More"
	}
}

func wordpressTab(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "overview", "plugins", "themes", "security", "updates", "activity":
		return strings.ToLower(strings.TrimSpace(value))
	default:
		return "overview"
	}
}

func wordpressTabURL(view WorkspaceView, siteID int64, tab string) templ.SafeURL {
	return templ.SafeURL(workspacePath(view, "/sites/"+formatJobID(siteID)+"/wordpress") + "?wp_tab=" + url.QueryEscape(wordpressTab(tab)))
}

func wordpressTabClass(view WorkspaceView, tab string) string {
	if wordpressTab(view.WordPressTab) == tab {
		return "is-active"
	}
	return ""
}

func statisticsReportURL(siteID int64, view WorkspaceView) string {
	path := "/sites/" + strconv.FormatInt(siteID, 10) + "/statistics/report"
	if view.SupportCustomerID > 0 {
		path += "?support_customer_id=" + strconv.FormatInt(view.SupportCustomerID, 10)
	}
	return path
}

func wordpressSecurityLabel(state types.WordPressSecurityState) string {
	if state.Score >= 80 {
		return "Good"
	}
	if state.Score >= 60 {
		return "Review"
	}
	return "Attention required"
}

func domainCurrentLabel(current string) string {
	switch current {
	case "overview":
		return "Overview"
	case "hosting", "web-server":
		return "Hosting"
	case "php":
		return "PHP"
	case "mail":
		return "Mail"
	case "dns":
		return "DNS"
	case "ssl":
		return "SSL/TLS"
	default:
		return domainToolLabel(current)
	}
}

func phpVersions(allowlist string) []string {
	var result []string
	for _, item := range strings.Split(allowlist, ",") {
		item = strings.TrimSpace(item)
		if item != "" {
			result = append(result, item)
		}
	}
	return result
}

func phpVersionsFromCapabilities(capabilities types.RuntimeCapabilities, allowlist string) []string {
	allowed := make(map[string]bool)
	for _, version := range phpVersions(allowlist) {
		allowed[version] = true
	}
	var result []string
	for _, version := range controlquota.ReadyPHPVersions(capabilities) {
		if allowed[version] {
			result = append(result, version)
		}
	}
	return result
}

func subscriptionDefaultPHPVersion(subscription types.SubscriptionSummary, capabilities types.RuntimeCapabilities) string {
	version, _ := controlquota.ResolveReadyPHPVersion(controlquota.Limits{PHPAllowlist: subscription.PHPAllowlist, DefaultPHPVersion: subscription.DefaultPHPVersion}, "", controlquota.ReadyPHPVersions(capabilities))
	return version
}

func routeTitle(route string) string {
	switch route {
	case "dashboard":
		return "Home"
	case "site-new":
		return "Add Website"
	case "sites", "site-detail", "site-files", "site-file-edit", "site-removal", "site-removal-progress":
		return "Websites & Domains"
	case "databases":
		return "Databases"
	case "backups":
		return "Backups"
	case "dns":
		return "DNS"
	case "certificates":
		return "SSL/TLS Certificates"
	case "mail":
		return "Mail"
	case "activity":
		return "Activity"
	case "customers", "customer-detail":
		return "Customers"
	case "subscriptions", "subscription-detail", "subscription-new":
		return "Subscriptions"
	case "service-plans", "plan-detail", "plan-new", "addon-detail", "addon-new", "reseller-plan-new", "reseller-plan-detail":
		return "Service Plans"
	case "tools-settings":
		return "Tools & Settings"
	case "tools-utilities":
		return "Tools & Utilities"
	case "resellers", "reseller-detail":
		return "Resellers"
	case "reseller-plans":
		return "Reseller Plans"
	case "my-resources":
		return "My Resources"
	default:
		return "Nakpanel"
	}
}

func routeActive(route string, candidates ...string) string {
	for _, candidate := range candidates {
		if route == candidate {
			return "is-active"
		}
	}
	return ""
}

func settingsFocusClass(view WorkspaceView) string {
	if view.SettingsFocus != "" {
		return "is-focused"
	}
	return ""
}

func planListType(view WorkspaceView) string {
	switch view.PlanType {
	case "addon", "reseller":
		return view.PlanType
	default:
		return "hosting"
	}
}

func planTypeClass(current, candidate string) string {
	if current == candidate {
		return "is-active"
	}
	return ""
}

func planEditorTab(view WorkspaceView) string {
	switch view.PlanTab {
	case "overview", "resources", "services", "customer-permissions", "defaults", "advanced":
		return view.PlanTab
	default:
		return "overview"
	}
}

func resellerPlanEditorTab(view WorkspaceView) string {
	if view.PlanTab == "permissions" {
		return "permissions"
	}
	return "resources"
}

func resellerPlanTabClass(view WorkspaceView, tab string) string {
	if resellerPlanEditorTab(view) == tab {
		return "is-active"
	}
	return ""
}

func planTabClass(view WorkspaceView, tab string) string {
	if planEditorTab(view) == tab {
		return "is-active"
	}
	return ""
}

func planTabURL(view WorkspaceView, tab string) string {
	base := "/service-plans/new"
	switch view.Route {
	case "plan-detail":
		base = "/service-plans/" + strconv.FormatInt(view.DetailID, 10)
	case "addon-new":
		base = "/service-plans/addons/new"
	case "addon-detail":
		base = "/service-plans/addons/" + strconv.FormatInt(view.DetailID, 10)
	case "reseller-plan-new":
		base = "/service-plans/resellers/new"
	case "reseller-plan-detail":
		base = "/service-plans/resellers/" + strconv.FormatInt(view.DetailID, 10)
	}
	return base + "?tab=" + tab
}

func planEditorDefault(capabilities types.RuntimeCapabilities) controlquota.Plan {
	phpVersions := controlquota.ReadyPHPVersions(capabilities)
	phpAllowlist := strings.Join(phpVersions, ",")
	phpVersion, _ := controlquota.ResolveReadyPHPVersion(controlquota.Limits{PHPAllowlist: phpAllowlist}, "", phpVersions)
	return controlquota.Plan{Name: "", DiskMB: 5120, MaxSites: 1, MaxDatabases: 2, BandwidthMB: 102400,
		MaxMailboxes: 0, BackupRetentionDays: 7, PHPAllowlist: phpAllowlist, DefaultPHPVersion: phpVersion,
		PHPFPMMaxChildren: 3, PHPMemoryMB: 128, SiteDiskQuotaMB: 5120, MaxBackups: 7,
		BackupStorageMB: 5120, IsActive: false, LifecycleStatus: types.PlanLifecycleDraft, OverusePolicy: types.PlanOveruseBlock,
		DiskWarningPercent: 80, TrafficWarningPercent: 80, MaxSubdomains: 0,
		MaxDomainAliases: 0, MaxFTPAccounts: 0, ValidityDays: -1, HostingEnabled: true,
		AllowDNS: true, AllowTLS: true, AllowBackups: true,
		Presets: types.PlanServicePresets{SchemaVersion: 1,
			Hosting: types.HostingPreset{WebServer: "nginx", PreferredDomain: "none", DefaultPHPVersion: phpVersion, AllowedPHPVersions: phpVersions},
			PHP:     types.PHPPreset{MaxExecutionSeconds: 30, MaxInputSeconds: 60, PostMaxMB: 128, UploadMaxMB: 128, FPMMaxRequests: 500, LogErrors: true},
			DNS:     types.DNSPreset{Mode: "primary", DefaultTTL: 3600}, Logs: types.LogsPreset{RotationEnabled: true, RetentionDays: 14}}}
}

func planForCreate(plans []controlquota.Plan, view WorkspaceView, capabilities types.RuntimeCapabilities) controlquota.Plan {
	if view.CloneFrom > 0 {
		if source, ok := planByID(plans, view.CloneFrom); ok {
			source.ID = 0
			source.Name += " Copy"
			source.IsActive = false
			source.LifecycleStatus = types.PlanLifecycleDraft
			source.Revision = 0
			source.LastValidatedAt = sql.NullTime{}
			source.ReadinessError = ""
			source.RevisionActorUserID = 0
			source.RevisionActorLabel = ""
			source.ChangeReason = ""
			return source
		}
	}
	return planEditorDefault(capabilities)
}

func addonEditorDefault() controlquota.Plan {
	return controlquota.Plan{IsActive: true, OverusePolicy: types.PlanOveruseBlock,
		DiskWarningPercent: 80, TrafficWarningPercent: 80,
		Presets: types.PlanServicePresets{SchemaVersion: 1}}
}

func planEditorLimitDisplayValue(value int, unit string) string {
	if value < 0 {
		return "0"
	}
	if unit == "MB" {
		switch planEditorLimitUnit(value) {
		case "TB":
			return strconv.Itoa(value / (1024 * 1024))
		case "GB":
			return strconv.Itoa(value / 1024)
		}
	}
	return strconv.Itoa(value)
}

func planEditorLimitUnit(value int) string {
	if value > 0 && value%(1024*1024) == 0 {
		return "TB"
	}
	if value > 0 && value%1024 == 0 {
		return "GB"
	}
	return "MB"
}

func planMatchesFilter(plan controlquota.Plan, view WorkspaceView) bool {
	if view.StatusFilter != "" && view.StatusFilter != planLifecycleStatus(plan) {
		return false
	}
	if view.ProviderFilter == "admin" && plan.ResellerID != 0 {
		return false
	}
	if view.ProviderFilter != "" && view.ProviderFilter != "admin" && view.ProviderFilter != strconv.FormatInt(plan.ResellerID, 10) {
		return false
	}
	query := strings.ToLower(strings.TrimSpace(view.SearchQuery))
	return query == "" || strings.Contains(strings.ToLower(plan.Name+" "+plan.Description), query)
}

func planLifecycleStatus(plan controlquota.Plan) string {
	if plan.LifecycleStatus != "" {
		return string(plan.LifecycleStatus)
	}
	if plan.IsActive {
		return string(types.PlanLifecycleActive)
	}
	return string(types.PlanLifecycleRetired)
}

func planReadinessLabel(plan controlquota.Plan) string {
	if plan.ReadinessError != "" {
		return "blocked"
	}
	if plan.LastValidatedAt.Valid {
		return "ready"
	}
	return "not validated"
}

func subscriptionComplianceLabel(subscription types.SubscriptionSummary) string {
	if subscription.ComplianceStatus == "" {
		return string(types.SubscriptionComplianceUnknown)
	}
	return string(subscription.ComplianceStatus)
}

func planRevisionCount(revisions []types.PlanRevision, planID int64) int {
	count := 0
	for _, revision := range revisions {
		if revision.PlanID == planID {
			count++
		}
	}
	return count
}

func planRevisionActor(revision types.PlanRevision) string {
	if strings.TrimSpace(revision.ActorLabel) != "" {
		return revision.ActorLabel
	}
	if revision.ActorUserID > 0 {
		return "User #" + strconv.FormatInt(revision.ActorUserID, 10)
	}
	return "System"
}

func planInputEnforcement(name string) string {
	switch name {
	case "disk_mb", "bandwidth_mb":
		return string(types.PlanEnforcementMeasuredLimit)
	case "max_sites", "max_subdomains", "max_domain_aliases", "max_databases", "max_mailboxes", "max_ftp_accounts", "max_backups", "backup_storage_mb", "max_tasks", "max_database_users", "max_mail_aliases", "max_scheduled_tasks", "max_applications", "container_storage_mb", "valkey_memory_mb", "max_php_workers", "max_php_releases", "max_wordpress_sites":
		return string(types.PlanEnforcementHardLimit)
	case "site_disk_quota_mb", "cpu_percent", "memory_limit_mb", "io_read_mbps", "io_write_mbps", "php_max_children", "php_memory_mb":
		return string(types.PlanEnforcementCreationDefault)
	default:
		return string(types.PlanEnforcementStoredOnly)
	}
}

func planEnforcementLabel(name string) string {
	switch types.PlanEnforcementKind(planInputEnforcement(name)) {
	case types.PlanEnforcementMeasuredLimit:
		return "Measured"
	case types.PlanEnforcementHardLimit:
		return "Hard limit"
	case types.PlanEnforcementCreationDefault:
		return "Provisioning default"
	default:
		return "Stored setting"
	}
}

func addonMatchesFilter(addon types.AddonPlan, view WorkspaceView) bool {
	if view.StatusFilter == "active" && !addon.IsActive || view.StatusFilter == "inactive" && addon.IsActive {
		return false
	}
	if view.ProviderFilter == "admin" && addon.ResellerID != 0 {
		return false
	}
	if view.ProviderFilter != "" && view.ProviderFilter != "admin" && view.ProviderFilter != strconv.FormatInt(addon.ResellerID, 10) {
		return false
	}
	query := strings.ToLower(strings.TrimSpace(view.SearchQuery))
	return query == "" || strings.Contains(strings.ToLower(addon.Name+" "+addon.Description), query)
}

func resellerPlanMatchesFilter(plan types.ResellerPlan, view WorkspaceView) bool {
	if view.StatusFilter == "active" && !plan.IsActive || view.StatusFilter == "inactive" && plan.IsActive {
		return false
	}
	if view.ProviderFilter != "" && view.ProviderFilter != "admin" {
		return false
	}
	query := strings.ToLower(strings.TrimSpace(view.SearchQuery))
	return query == "" || strings.Contains(strings.ToLower(plan.Name+" "+plan.Description), query)
}

func formatPlanPrice(value sql.NullInt64) string {
	if !value.Valid {
		return "Not set"
	}
	return fmt.Sprintf("$%.2f", float64(value.Int64)/100)
}

func planProvider(plan controlquota.Plan, resellers []types.Reseller) string {
	if plan.ResellerID == 0 {
		return "Administrator"
	}
	for _, reseller := range resellers {
		if reseller.ID == plan.ResellerID {
			if reseller.Company != "" {
				return reseller.Company
			}
			return reseller.DisplayName
		}
	}
	return "Reseller"
}

func planSubscriptionStats(planID int64, subscriptions []types.SubscriptionSummary) (int, int) {
	total, pending := 0, 0
	for _, subscription := range subscriptions {
		if subscription.PlanID != planID {
			continue
		}
		total++
		if subscription.SyncStatus != "" && subscription.SyncStatus != "in_sync" {
			pending++
		}
	}
	return total, pending
}

func planSubscriptionCount(planID int64, subscriptions []types.SubscriptionSummary) int {
	total, _ := planSubscriptionStats(planID, subscriptions)
	return total
}

func planSyncLabel(planID int64, subscriptions []types.SubscriptionSummary) string {
	pending, failed, excluded := 0, 0, 0
	for _, sub := range subscriptions {
		if sub.PlanID != planID {
			continue
		}
		switch {
		case sub.SyncMode == "locked" || sub.SyncMode == "custom":
			excluded++
		case sub.SyncStatus == "out_of_sync" || sub.SyncError != "":
			failed++
		case sub.SyncStatus != "in_sync":
			pending++
		}
	}
	label := "In sync"
	if failed > 0 {
		label = strconv.Itoa(failed) + " failed"
	} else if pending > 0 {
		label = strconv.Itoa(pending) + " pending"
	}
	if excluded > 0 {
		label += "; " + strconv.Itoa(excluded) + " excluded"
	}
	return label
}

func addonByID(items []types.AddonPlan, id int64) (types.AddonPlan, bool) {
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
	}
	return types.AddonPlan{}, false
}

func addonProvider(addon types.AddonPlan, resellers []types.Reseller) string {
	return planProvider(controlquota.Plan{ResellerID: addon.ResellerID}, resellers)
}

func addonAsPlan(addon types.AddonPlan) controlquota.Plan {
	e := addon.Entitlements
	return controlquota.Plan{ID: addon.ID, Name: addon.Name, Description: addon.Description, DiskMB: e.DiskMB,
		MaxSites: e.MaxSites, MaxDatabases: e.MaxDatabases, BandwidthMB: e.BandwidthMB,
		MaxMailboxes: e.MaxMailboxes, AllowSSH: e.AllowSSH, AllowDNS: e.AllowDNS,
		BackupRetentionDays: e.BackupRetentionDays, PHPAllowlist: e.PHPAllowlist,
		PHPFPMMaxChildren: e.PHPFPMMaxChildren, PHPMemoryMB: e.PHPMemoryMB,
		SiteDiskQuotaMB: e.SiteDiskQuotaMB, MaxBackups: e.MaxBackups, BackupStorageMB: e.BackupStorageMB,
		MaxSubdomains: e.MaxSubdomains, MaxDomainAliases: e.MaxDomainAliases, MaxFTPAccounts: e.MaxFTPAccounts,
		AllowTLS: e.AllowTLS, AllowBackups: e.AllowBackups, AllowPHPSettings: e.AllowPHPSettings,
		Presets: e.ServicePresets, IsActive: addon.IsActive, Revision: addon.Revision,
		OverusePolicy: types.PlanOveruseBlock, DiskWarningPercent: 80, TrafficWarningPercent: 80,
		ValidityDays: -1, DefaultPHPVersion: e.DefaultPHPVersion, HostingPolicy: e.HostingPolicy}
}

func containsCSV(value, wanted string) bool {
	for _, item := range strings.Split(value, ",") {
		if strings.TrimSpace(item) == wanted {
			return true
		}
	}
	return false
}

func planEditorTitle(plan controlquota.Plan, addon bool) string {
	if plan.ID > 0 {
		return plan.Name
	}
	if addon {
		return "Add an Add-on"
	}
	return "Add a Plan"
}

func planEditorNameLabel(addon bool) string {
	if addon {
		return "Add-on name"
	}
	return "Plan name"
}

func planEditorDescription(plan controlquota.Plan, addon bool) string {
	if addon {
		return "Extend a subscription with additional resources and permissions."
	}
	if plan.ID > 0 {
		return "Edit the plan revision and synchronize eligible subscriptions."
	}
	return "Create a reusable hosting entitlement for new subscriptions."
}

func planEditorAction(addon bool) string {
	if addon {
		return "/addons"
	}
	return "/plans"
}

func planListBackURL(addon bool) string {
	if addon {
		return "/service-plans?type=addon"
	}
	return "/service-plans?type=hosting"
}

func planEditorSubmitLabel(plan controlquota.Plan, addon bool) string {
	if plan.ID == 0 {
		if addon {
			return "Create Add-on"
		}
		return "Create Plan"
	}
	if addon {
		return "Update Add-on"
	}
	return "Update & Sync"
}

func planEditorSaveTitle(plan controlquota.Plan, addon bool) string {
	if plan.ID == 0 {
		return "Create new revision source"
	}
	if addon {
		return "Save add-on revision"
	}
	return "Save and synchronize"
}

func planEditorSaveHint(plan controlquota.Plan, addon bool) string {
	if plan.ID == 0 {
		return "Limits are validated against provider capacity before saving."
	}
	if addon {
		return "Subscriptions using this add-on are queued for synchronization."
	}
	return "Locked and custom subscriptions are not changed."
}

func planPHPVersions(plan controlquota.Plan, capabilities types.RuntimeCapabilities) []string {
	if plan.PHPAllowlist == "" && plan.ID == 0 {
		return controlquota.ReadyPHPVersions(capabilities)
	}
	return phpVersionsFromCapabilities(capabilities, plan.PHPAllowlist)
}

func stringInSlice(items []string, wanted string) bool {
	for _, item := range items {
		if item == wanted {
			return true
		}
	}
	return false
}

func subscriptionPHPVersions(items []types.SubscriptionSummary, capabilities types.RuntimeCapabilities) []string {
	seen := make(map[string]bool)
	var out []string
	for _, item := range items {
		for _, version := range phpVersionsFromCapabilities(capabilities, item.PHPAllowlist) {
			if version = strings.TrimSpace(version); version != "" && !seen[version] {
				seen[version] = true
				out = append(out, version)
			}
		}
	}
	if preferred, err := controlquota.ResolveReadyPHPVersion(controlquota.Limits{PHPAllowlist: strings.Join(out, ",")}, "", out); err == nil {
		for index, version := range out {
			if version == preferred {
				copy(out[1:index+1], out[0:index])
				out[0] = preferred
				break
			}
		}
	}
	return out
}

func customSubscriptionPHPVersions(subscription types.SubscriptionSummary, capabilities types.RuntimeCapabilities) []string {
	return planPHPVersions(controlquota.Plan{PHPAllowlist: subscription.PHPAllowlist}, capabilities)
}

func ariaCurrent(active string) string {
	if active != "" {
		return "page"
	}
	return "false"
}

func customerByID(customers []types.Customer, id int64) (types.Customer, bool) {
	for _, customer := range customers {
		if customer.ID == id {
			return customer, true
		}
	}
	return types.Customer{}, false
}

func subscriptionByID(subscriptions []types.SubscriptionSummary, id int64) (types.SubscriptionSummary, bool) {
	for _, subscription := range subscriptions {
		if subscription.ID == id {
			return subscription, true
		}
	}
	return types.SubscriptionSummary{}, false
}

func sitesInDomainOrder(sites []dashboard.Site) []dashboard.Site {
	byID := make(map[int64]dashboard.Site, len(sites))
	children := make(map[int64][]dashboard.Site)
	var roots []dashboard.Site
	for _, item := range sites {
		byID[item.ID] = item
	}
	for _, item := range sites {
		if item.ParentSiteID == 0 || item.ParentSiteID == item.ID {
			roots = append(roots, item)
		} else if _, ok := byID[item.ParentSiteID]; ok {
			children[item.ParentSiteID] = append(children[item.ParentSiteID], item)
		} else {
			roots = append(roots, item)
		}
	}
	less := func(items []dashboard.Site) {
		sort.SliceStable(items, func(i, j int) bool { return items[i].Domain < items[j].Domain })
	}
	less(roots)
	for _, items := range children {
		less(items)
	}
	ordered := make([]dashboard.Site, 0, len(sites))
	visited := make(map[int64]bool, len(sites))
	var visit func(dashboard.Site)
	visit = func(item dashboard.Site) {
		if visited[item.ID] {
			return
		}
		visited[item.ID] = true
		ordered = append(ordered, item)
		for _, child := range children[item.ID] {
			visit(child)
		}
	}
	for _, item := range roots {
		visit(item)
	}
	for _, item := range sites {
		visit(item)
	}
	return ordered
}

func parentDomain(sites []dashboard.Site, item dashboard.Site) string {
	if item.ParentSiteID == 0 {
		return ""
	}
	for _, candidate := range sites {
		if candidate.ID == item.ParentSiteID {
			return candidate.Domain
		}
	}
	return ""
}

func childSites(sites []dashboard.Site, parentID int64) []dashboard.Site {
	children := make([]dashboard.Site, 0)
	for _, item := range sites {
		if item.ParentSiteID == parentID {
			children = append(children, item)
		}
	}
	sort.SliceStable(children, func(i, j int) bool { return children[i].Domain < children[j].Domain })
	return children
}

func activeSubscriptionForSite(subscriptions []types.SubscriptionSummary, site dashboard.Site) bool {
	subscription, ok := subscriptionForSite(subscriptions, site)
	return ok && subscription.Status == "active"
}

func siteByID(sites []dashboard.Site, id int64) (dashboard.Site, bool) {
	for _, item := range sites {
		if item.ID == id {
			return item, true
		}
	}
	return dashboard.Site{}, false
}

func planByID(plans []controlquota.Plan, id int64) (controlquota.Plan, bool) {
	for _, item := range plans {
		if item.ID == id {
			return item, true
		}
	}
	return controlquota.Plan{}, false
}

func resellerByID(items []types.Reseller, id int64) (types.Reseller, bool) {
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
	}
	return types.Reseller{}, false
}
func customersForReseller(items []types.Customer, id int64) []types.Customer {
	var out []types.Customer
	for _, item := range items {
		if item.ResellerID == id {
			out = append(out, item)
		}
	}
	return out
}
func plansForReseller(items []controlquota.Plan, id int64) []controlquota.Plan {
	var out []controlquota.Plan
	for _, item := range items {
		if item.ResellerID == id {
			out = append(out, item)
		}
	}
	return out
}
func subscriptionsForReseller(items []types.SubscriptionSummary, id int64) []types.SubscriptionSummary {
	var out []types.SubscriptionSummary
	for _, item := range items {
		if item.ResellerID == id {
			out = append(out, item)
		}
	}
	return out
}
func addonsForProvider(items []types.AddonPlan, resellerID int64) []types.AddonPlan {
	result := make([]types.AddonPlan, 0, len(items))
	for _, item := range items {
		if item.ResellerID == resellerID && item.IsActive {
			result = append(result, item)
		}
	}
	return result
}
func providerName(customer types.Customer, resellers []types.Reseller) string {
	if customer.ResellerID == 0 {
		return "Administrator"
	}
	if r, ok := resellerByID(resellers, customer.ResellerID); ok {
		if r.DisplayName != "" {
			return r.DisplayName
		}
		return r.Email
	}
	return "Reseller"
}
func resellerPlanByName(items []types.ResellerPlan, name string) (types.ResellerPlan, bool) {
	for _, item := range items {
		if item.Name == name {
			return item, true
		}
	}
	return types.ResellerPlan{}, false
}

func resellerPlanByID(items []types.ResellerPlan, id int64) (types.ResellerPlan, bool) {
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
	}
	return types.ResellerPlan{}, false
}

func resellerPlanDefault() types.ResellerPlan {
	return types.ResellerPlan{MaxCustomers: 10, MaxSubscriptions: 20, DiskMB: 102400,
		MaxSites: 20, MaxSubdomains: 40, MaxDomainAliases: 20, MaxDatabases: 40,
		BandwidthMB: 1024000, MaxMailboxes: 0, MaxFTPAccounts: 20, MaxBackups: 20,
		BackupStorageMB: 102400, AllowCustomPlans: true, AllowDNS: true, AllowTLS: true,
		AllowBackups: true, IsActive: true}
}

func resellerPlanEditorTitle(plan types.ResellerPlan) string {
	if plan.ID > 0 {
		return plan.Name
	}
	return "Add Reseller Plan"
}

func resellerPlanEditorSaveTitle(plan types.ResellerPlan) string {
	if plan.ID > 0 {
		return "Update reseller allocation"
	}
	return "Create reseller plan"
}

func resellerPlanEditorSubmitLabel(plan types.ResellerPlan) string {
	if plan.ID > 0 {
		return "Update Plan"
	}
	return "Create Plan"
}
func yesNo(value bool) string {
	if value {
		return "Yes"
	}
	return "No"
}

func latestWordPressRemoval(operations []controlwordpress.Operation) *types.WordPressRemovalResult {
	for _, operation := range operations {
		if operation.Kind == types.WordPressActionUninstall && operation.Result.Removal != nil {
			result := *operation.Result.Removal
			if result.BackupID == 0 {
				result.BackupID = operation.BackupID
			}
			return &result
		}
	}
	return nil
}
func planActiveStatus(value bool) string {
	if value {
		return "active"
	}
	return "inactive"
}
func formatProviderID(id int64) string {
	if id == 0 {
		return "Administrator"
	}
	return "Reseller #" + strconv.FormatInt(id, 10)
}

func subscriptionsForCustomer(items []types.SubscriptionSummary, customerID int64) []types.SubscriptionSummary {
	if customerID == 0 {
		return items
	}
	result := make([]types.SubscriptionSummary, 0)
	for _, item := range items {
		if item.CustomerID == customerID {
			result = append(result, item)
		}
	}
	return result
}

func activeSubscriptions(items []types.SubscriptionSummary) []types.SubscriptionSummary {
	result := make([]types.SubscriptionSummary, 0, len(items))
	for _, item := range items {
		if item.Status == "active" {
			result = append(result, item)
		}
	}
	return result
}

func sitesForCustomer(items []dashboard.Site, customerID int64) []dashboard.Site {
	if customerID == 0 {
		return items
	}
	result := make([]dashboard.Site, 0)
	for _, item := range items {
		if item.CustomerID == customerID {
			result = append(result, item)
		}
	}
	return result
}

func databasesForCustomer(items []dashboard.Database, customerID int64) []dashboard.Database {
	if customerID == 0 {
		return items
	}
	result := make([]dashboard.Database, 0)
	for _, item := range items {
		if item.CustomerID == customerID {
			result = append(result, item)
		}
	}
	return result
}

func selectedSubscription(items []types.SubscriptionSummary, selected int64) []types.SubscriptionSummary {
	if selected == 0 {
		return items
	}
	result := make([]types.SubscriptionSummary, 0, 1)
	for _, item := range items {
		if item.ID == selected {
			result = append(result, item)
		}
	}
	return result
}

func sitesForSubscription(items []dashboard.Site, subscriptionID int64) []dashboard.Site {
	if subscriptionID == 0 {
		return items
	}
	result := make([]dashboard.Site, 0)
	for _, item := range items {
		if item.SubscriptionID == subscriptionID {
			result = append(result, item)
		}
	}
	return result
}

func accountForSubscription(items []types.SubscriptionSystemAccount, subscriptionID int64) (types.SubscriptionSystemAccount, bool) {
	for _, item := range items {
		if item.SubscriptionID == subscriptionID {
			return item, true
		}
	}
	return types.SubscriptionSystemAccount{}, false
}

func subscriptionValkeyUnavailable(items []types.SubscriptionSystemAccount, subscriptionID int64) bool {
	account, found := accountForSubscription(items, subscriptionID)
	policy := account.EffectivePolicy
	return !found || !policy.Permissions.Valkey || !policy.Valkey.Enabled ||
		(policy.Resources.ValkeyMemoryMB != -1 && policy.Resources.ValkeyMemoryMB < 16) ||
		(policy.Valkey.MemoryMB != -1 && policy.Valkey.MemoryMB < 16) ||
		(policy.Valkey.MaxClients != -1 && policy.Valkey.MaxClients < 1) ||
		(policy.Valkey.CPUPercent != -1 && policy.Valkey.CPUPercent < 1) ||
		(policy.Resources.CPUPercent != -1 && policy.Resources.CPUPercent < 1) ||
		(policy.Valkey.ProcessLimit != -1 && policy.Valkey.ProcessLimit < 8) ||
		(policy.Resources.MaxTasks != -1 && policy.Resources.MaxTasks < 8)
}

func sftpForSubscription(items []dashboard.SFTPIdentity, subscriptionID int64) []dashboard.SFTPIdentity {
	var out []dashboard.SFTPIdentity
	for _, item := range items {
		if item.SubscriptionID == subscriptionID {
			out = append(out, item)
		}
	}
	return out
}

func tasksForSubscription(items []dashboard.ScheduledTask, subscriptionID int64) []dashboard.ScheduledTask {
	var out []dashboard.ScheduledTask
	for _, item := range items {
		if item.SubscriptionID == subscriptionID {
			out = append(out, item)
		}
	}
	return out
}

func tasksForSite(items []dashboard.ScheduledTask, siteID int64) []dashboard.ScheduledTask {
	var out []dashboard.ScheduledTask
	for _, item := range items {
		if item.SiteID == siteID {
			out = append(out, item)
		}
	}
	return out
}

func taskRunsForTask(items []types.ScheduledTaskRun, taskID int64) []types.ScheduledTaskRun {
	var out []types.ScheduledTaskRun
	for _, item := range items {
		if item.TaskID == taskID {
			out = append(out, item)
		}
	}
	return out
}

func ftpForSubscription(items []types.FTPAccount, subscriptionID int64) []types.FTPAccount {
	var out []types.FTPAccount
	for _, item := range items {
		if item.SubscriptionID == subscriptionID {
			out = append(out, item)
		}
	}
	return out
}

func ftpForSite(items []types.FTPAccount, siteID int64) []types.FTPAccount {
	var out []types.FTPAccount
	for _, item := range items {
		if item.SiteID == siteID {
			out = append(out, item)
		}
	}
	return out
}

func gitForSite(items []types.GitRepository, siteID int64) (types.GitRepository, bool) {
	for _, item := range items {
		if item.SiteID == siteID {
			return item, true
		}
	}
	return types.GitRepository{}, false
}

func protectedDirectoriesForSite(items []types.ProtectedDirectory, siteID int64) []types.ProtectedDirectory {
	var out []types.ProtectedDirectory
	for _, item := range items {
		if item.SiteID == siteID {
			out = append(out, item)
		}
	}
	return out
}

func gitDeploymentsForRepository(items []types.GitDeployment, repositoryID int64) []types.GitDeployment {
	var out []types.GitDeployment
	for _, item := range items {
		if item.RepositoryID == repositoryID {
			out = append(out, item)
		}
	}
	return out
}

func valkeyForSubscription(items []types.ValkeyInstance, subscriptionID int64) (types.ValkeyInstance, bool) {
	for _, item := range items {
		if item.SubscriptionID == subscriptionID {
			return item, true
		}
	}
	return types.ValkeyInstance{}, false
}

func usageForSite(items []dashboard.SiteUsage, siteID int64) (dashboard.SiteUsage, bool) {
	for _, item := range items {
		if item.SiteID == siteID {
			return item, true
		}
	}
	return dashboard.SiteUsage{}, false
}

func domainDNSState(data dashboard.Phase6Data, siteID int64) string {
	if zone, ok := dnsZoneForSite(data.DNSZones, siteID); ok {
		return displayFallback(zone.Status, "configured")
	}
	return "Not configured"
}

func domainDNSStateForSite(data dashboard.Phase6Data, site dashboard.Site) string {
	if zone, ok := dnsZoneForSiteWorkspace(data.DNSZones, data.DNSRecords, site); ok {
		return displayFallback(zone.Status, "configured")
	}
	return "Not configured"
}

func dnsZoneDescription(site dashboard.Site) string {
	if site.ParentSiteID > 0 && site.DNSZoneMode == "parent" {
		return "parent zone configuration"
	}
	return "domain zone configuration"
}

func stagingTargets(items []dashboard.Site, site dashboard.Site) []dashboard.Site {
	result := make([]dashboard.Site, 0)
	for _, item := range items {
		if item.ID != site.ID && item.SubscriptionID == site.SubscriptionID {
			result = append(result, item)
		}
	}
	return result
}

func stagingForSite(items []types.StagingOperation, siteID int64) []types.StagingOperation {
	result := make([]types.StagingOperation, 0)
	for _, item := range items {
		if item.SourceSiteID == siteID || item.TargetSiteID == siteID {
			result = append(result, item)
		}
	}
	return result
}

func applicationPresetsForPolicy(items []types.ApplicationPreset, policy types.HostingPolicy) []types.ApplicationPreset {
	result := make([]types.ApplicationPreset, 0)
	for _, preset := range items {
		if preset.Active && stringInSlice(policy.Applications.AllowedCatalogSlugs, preset.Slug) &&
			stringInSlice(policy.Applications.AllowedRuntimes, preset.Runtime) {
			result = append(result, preset)
		}
	}
	return result
}

func applicationDeploymentAvailable(items []types.ApplicationPreset, policy types.HostingPolicy) bool {
	return policy.Permissions.CustomOCIImages || len(applicationPresetsForPolicy(items, policy)) > 0
}

func mailForSubscription(items []dashboard.MailDomain, subscriptionID int64) []dashboard.MailDomain {
	var out []dashboard.MailDomain
	for _, item := range items {
		if item.SubscriptionID == subscriptionID {
			out = append(out, item)
		}
	}
	return out
}

func mailboxesForSubscription(items []dashboard.Mailbox, subscriptionID int64) []dashboard.Mailbox {
	var out []dashboard.Mailbox
	for _, item := range items {
		if item.SubscriptionID == subscriptionID {
			out = append(out, item)
		}
	}
	return out
}

func mailAliasesForSubscription(items []dashboard.MailAlias, subscriptionID int64) []dashboard.MailAlias {
	var out []dashboard.MailAlias
	for _, item := range items {
		if item.SubscriptionID == subscriptionID {
			out = append(out, item)
		}
	}
	return out
}

func formatMailboxQuota(quotaMB int) string {
	if quotaMB <= 0 {
		return "Unlimited"
	}
	return fmt.Sprintf("%d MB", quotaMB)
}

func applicationsForSubscription(items []dashboard.Application, subscriptionID int64) []dashboard.Application {
	var out []dashboard.Application
	for _, item := range items {
		if item.SubscriptionID == subscriptionID {
			out = append(out, item)
		}
	}
	return out
}

func subscriptionTabPath(view WorkspaceView, subscriptionID int64, tab string) templ.SafeURL {
	return templ.SafeURL(workspacePath(view, "/subscriptions/"+formatJobID(subscriptionID)) + "?tab=" + tab)
}

func subscriptionDrawerPath(view WorkspaceView, subscriptionID int64, drawer string) templ.SafeURL {
	return templ.SafeURL(string(subscriptionTabPath(view, subscriptionID, view.Tab)) + "&drawer=" + url.QueryEscape(drawer))
}

func subscriptionTabClass(active, tab string) string {
	if active == tab {
		return "is-active"
	}
	return ""
}

// tonePillClass returns the whole class name rather than a fragment, because
// Tailwind only keeps rules whose class appears as a complete literal in a
// scanned file. Building "np-status-pill-" + tone in markup silently purged
// all five tone rules.
func tonePillClass(tone string) string {
	switch tone {
	case "ok":
		return "np-status-pill-ok"
	case "pend":
		return "np-status-pill-pend"
	case "run":
		return "np-status-pill-run"
	case "fail":
		return "np-status-pill-fail"
	default:
		return "np-status-pill-susp"
	}
}

func statusPillFullClass(state string) string { return tonePillClass(statusPillClass(state)) }

func timelineDotClass(tone string) string {
	switch tone {
	case "ok":
		return "np-timeline-dot is-ok"
	case "fail":
		return "np-timeline-dot is-fail"
	default:
		return "np-timeline-dot is-run"
	}
}

func databasesForSubscription(items []dashboard.Database, subscriptionID int64) []dashboard.Database {
	if subscriptionID == 0 {
		return items
	}
	result := make([]dashboard.Database, 0)
	for _, item := range items {
		if item.SubscriptionID == subscriptionID {
			result = append(result, item)
		}
	}
	return result
}

func csrfField(token string) string { return token }

func workspacePath(view WorkspaceView, path string) string {
	if view.SupportCustomerID > 0 {
		if strings.HasPrefix(path, "/sites/") || strings.HasPrefix(path, "/subscriptions/") || strings.HasPrefix(path, "/site-removals/") || strings.HasPrefix(path, "/backups/") {
			return "/support/customers/" + strconv.FormatInt(view.SupportCustomerID, 10) + path
		}
		page := strings.TrimPrefix(path, "/")
		if strings.Contains(page, "/") {
			page = strings.Split(page, "/")[0]
		}
		if page == "" {
			page = "dashboard"
		}
		return "/support/customers/" + strconv.FormatInt(view.SupportCustomerID, 10) + "/" + page
	}
	return path
}

func siteCreateKind(kind string) string {
	switch kind {
	case "wordpress", "git":
		return kind
	default:
		return "php"
	}
}

func siteCreateChoicePath(view WorkspaceView, kind string) string {
	values := url.Values{"type": {siteCreateKind(kind)}}
	if view.SelectedSubscription > 0 {
		values.Set("subscription_id", strconv.FormatInt(view.SelectedSubscription, 10))
	}
	return siteCreateBasePath(view) + "?" + values.Encode()
}

func siteCreateBasePath(view WorkspaceView) string {
	if view.SupportCustomerID > 0 {
		return "/support/customers/" + strconv.FormatInt(view.SupportCustomerID, 10) + "/site-new"
	}
	return "/sites/new"
}

func siteCreateSubmitLabel(kind string) string {
	switch siteCreateKind(kind) {
	case "wordpress":
		return "Set up WordPress"
	case "git":
		return "Create website"
	default:
		return "Create PHP website"
	}
}

func siteOverviewHeading(site dashboard.Site, wordpress *controlwordpress.Workspace) string {
	if site.Status == "failed" || site.SettingsStatus == "failed" {
		return "Website needs attention"
	}
	if site.Status != "active" || site.SettingsStatus == "pending" {
		return "Preparing website"
	}
	switch siteOverviewWordPressState(wordpress) {
	case "failed":
		return "WordPress needs attention"
	case "removing":
		return "Removing WordPress"
	case "installing":
		return "Installing WordPress"
	}
	return "Website is active"
}

func siteOverviewWordPressState(workspace *controlwordpress.Workspace) string {
	if workspace == nil || workspace.Instance == nil {
		return ""
	}
	instance := workspace.Instance
	if instance.ObservedState == "failed" {
		return "failed"
	}
	if instance.ObservedState == "removed" {
		return "removed"
	}
	if instance.DesiredState == "absent" {
		return "removing"
	}
	if instance.ObservedState == "healthy" || instance.ObservedState == "present" || instance.InstalledVersion != "" {
		return "ready"
	}
	return "installing"
}

func siteWebsiteURL(site dashboard.Site) string {
	if site.TLSStatus == "active" {
		return "https://" + site.Domain
	}
	return "http://" + site.Domain
}

type fileCrumb struct{ Label, Path string }

func fileBasePath(view WorkspaceView, siteID int64) string {
	return workspacePath(view, "/sites/"+strconv.FormatInt(siteID, 10)+"/files")
}

func fileManagerPath(view WorkspaceView, siteID int64, rel string) string {
	base := fileBasePath(view, siteID)
	if strings.Trim(rel, "/") == "" {
		return base
	}
	return base + "?path=" + url.QueryEscape(strings.Trim(rel, "/"))
}

func fileActionPath(view WorkspaceView, siteID int64, action string, rel string) string {
	base := fileBasePath(view, siteID) + "/" + action
	if strings.Trim(rel, "/") == "" {
		return base
	}
	return base + "?path=" + url.QueryEscape(strings.Trim(rel, "/"))
}

func fileEntryPath(view WorkspaceView, siteID int64, action, rel string) string {
	return fileBasePath(view, siteID) + "/" + action + "?path=" + url.QueryEscape(rel)
}

func fileParent(rel string) string {
	rel = strings.Trim(rel, "/")
	if rel == "" {
		return ""
	}
	parent := path.Dir(rel)
	if parent == "." {
		return ""
	}
	return parent
}

func fileCrumbs(rel string) []fileCrumb {
	result := []fileCrumb{{Label: "public_html", Path: ""}}
	current := ""
	for _, part := range strings.Split(strings.Trim(rel, "/"), "/") {
		if part == "" {
			continue
		}
		current = path.Join(current, part)
		result = append(result, fileCrumb{Label: part, Path: current})
	}
	return result
}

func fileMode(mode uint32) string { return fmt.Sprintf("%04o", mode) }

func fileKindIcon(entry types.FileEntry) string {
	if entry.Kind == types.FileKindDirectory {
		return "folder"
	}
	if entry.Archive {
		return "file-archive"
	}
	switch strings.ToLower(path.Ext(entry.Name)) {
	case ".php", ".js", ".css", ".html", ".htm", ".json", ".xml", ".sh", ".sql", ".yaml", ".yml":
		return "file-code"
	default:
		return "file"
	}
}

func filePageCount(total, perPage int) int {
	if perPage <= 0 {
		return 1
	}
	pages := (total + perPage - 1) / perPage
	if pages < 1 {
		return 1
	}
	return pages
}

func filePagePath(view WorkspaceView, data *FileManagerView, pageNumber int) string {
	values := url.Values{}
	if data.Path != "" {
		values.Set("path", data.Path)
	}
	if data.Query != "" {
		values.Set("q", data.Query)
	}
	if data.Sort != "" {
		values.Set("sort", data.Sort)
	}
	if data.Order != "" {
		values.Set("order", data.Order)
	}
	values.Set("page", strconv.Itoa(pageNumber))
	return fileBasePath(view, data.SiteID) + "?" + values.Encode()
}

func fileSortPath(view WorkspaceView, data *FileManagerView, field string) string {
	values := url.Values{}
	if data.Path != "" {
		values.Set("path", data.Path)
	}
	if data.Query != "" {
		values.Set("q", data.Query)
	}
	current := strings.ToLower(strings.TrimSpace(data.Sort))
	if current == "" {
		current = "name"
	}
	values.Set("sort", field)
	if current == field && !strings.EqualFold(data.Order, "desc") {
		values.Set("order", "desc")
	} else {
		values.Set("order", "asc")
	}
	return fileBasePath(view, data.SiteID) + "?" + values.Encode()
}

func fileSortClass(data *FileManagerView, field string) string {
	current := strings.ToLower(strings.TrimSpace(data.Sort))
	if current == "" {
		current = "name"
	}
	className := "np-file-sort"
	if current == field {
		className += " is-active"
		if strings.EqualFold(data.Order, "desc") {
			className += " is-desc"
		} else {
			className += " is-asc"
		}
	}
	return className
}

func uploadLimitLabel(bytes int64) string { return formatBytes(bytes) }

func fileEmptyTitle(query string) string {
	if strings.TrimSpace(query) != "" {
		return "No matching files"
	}
	return "This folder is empty"
}

func fileEmptyCopy(query string) string {
	if strings.TrimSpace(query) != "" {
		return "Try another filename or open a different folder."
	}
	return "Upload content or create the first file or folder."
}

func canOpenSubscriptionDetails(view WorkspaceView) bool { return view.SupportCustomerID == 0 }

func subscriptionUsagePath(id int64, details bool, view WorkspaceView) string {
	if details {
		return "/subscriptions/" + strconv.FormatInt(id, 10)
	}
	return withSubscription(workspacePath(view, "/dashboard"), id)
}

func withSubscription(path string, subscriptionID int64) string {
	if subscriptionID <= 0 {
		return path
	}
	separator := "?"
	if strings.Contains(path, "?") {
		separator = "&"
	}
	return path + separator + "subscription_id=" + strconv.FormatInt(subscriptionID, 10)
}

func backupPhase6(data dashboard.Phase6Data) dashboard.Phase6Data {
	return dashboard.Phase6Data{Backups: data.Backups, Restores: data.Restores}
}

type usageMeterData struct {
	Percent string
	Class   string
}

func formatTLSStatus(site dashboard.Site) string {
	status := site.TLSStatus
	if status == "" {
		status = "none"
	}
	if site.TLSIssuer != "" {
		status += " / " + site.TLSIssuer
	}
	if site.TLSExpiresAt.Valid {
		status += " / expires " + site.TLSExpiresAt.Time.UTC().Format("2006-01-02")
	}
	return status
}

func formatTLSState(site dashboard.Site) string {
	if site.TLSStatus == "" {
		return "none"
	}
	return site.TLSStatus
}

func displayFallback(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func tlsWorkspaceClass(site dashboard.Site) string {
	if strings.EqualFold(site.TLSStatus, "active") {
		return "is-secured"
	}
	return "is-unsecured"
}

func tlsWorkspaceTitle(site dashboard.Site) string {
	if strings.EqualFold(site.TLSStatus, "active") {
		return "This domain is secured"
	}
	return "This domain is not fully secured"
}

func tlsWorkspaceCopy(site dashboard.Site) string {
	if strings.EqualFold(site.TLSStatus, "active") {
		return "A certificate is installed. Keep renewal and HTTPS redirect aligned with the hosting policy."
	}
	return "Issue an ACME certificate or upload a trusted certificate before enabling HTTPS redirect."
}

func formatTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format("2006-01-02 15:04")
}

func formatUnix(value int64) string {
	if value <= 0 {
		return ""
	}
	return time.Unix(value, 0).UTC().Format("2006-01-02 15:04")
}

func formatNullableTime(value dashboard.NullableTime) string {
	if !value.Valid {
		return ""
	}
	return formatTime(value.Time)
}

func formatBytes(size int64) string {
	if size < 1024 {
		return fmt.Sprintf("%d B", size)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	value := float64(size)
	for _, unit := range units {
		value /= 1024
		if value < 1024 || unit == units[len(units)-1] {
			if value < 10 {
				return fmt.Sprintf("%.1f %s", value, unit)
			}
			return fmt.Sprintf("%.0f %s", value, unit)
		}
	}
	return fmt.Sprintf("%d B", size)
}

func formatEnabled(value bool) string {
	if value {
		return "Enabled"
	}
	return "Disabled"
}

func joinStrings(values []string) string { return strings.Join(values, ",") }

func policyForSite(items []dashboard.SitePolicy, siteID int64) (types.HostingPolicy, bool) {
	for _, item := range items {
		if item.SiteID == siteID {
			return item.EffectivePolicy, true
		}
	}
	return types.HostingPolicy{}, false
}

func sitePolicyView(items []dashboard.SitePolicy, siteID int64) (dashboard.SitePolicy, bool) {
	for _, item := range items {
		if item.SiteID == siteID {
			return item, true
		}
	}
	return dashboard.SitePolicy{}, false
}

func sitePolicyScopeCustomized(item dashboard.SitePolicy, scope string) bool {
	var patch map[string]json.RawMessage
	if json.Unmarshal(item.SiteOverride, &patch) != nil {
		return false
	}
	value, ok := patch[scope]
	return ok && len(value) > 0 && string(value) != "null"
}

func policyInheritanceLabel(customized bool) string {
	if customized {
		return "Customized"
	}
	return "Inherited"
}

func inheritanceBadgeClass(customized bool) string {
	if customized {
		return "np-inheritance-badge is-custom"
	}
	return "np-inheritance-badge"
}

func siteServiceTab(tab string) bool {
	switch tab {
	case "access", "web-server", "php", "logs", "scheduled-tasks", "statistics", "git", "applications", "containers", "staging", "redis", "mail":
		return true
	default:
		return false
	}
}

func applicationForID(items []dashboard.Application, id int64) (dashboard.Application, bool) {
	for _, item := range items {
		if item.ID == id {
			return item, true
		}
	}
	return dashboard.Application{}, false
}

func applicationsForSite(items []dashboard.Application, siteID int64) []dashboard.Application {
	var result []dashboard.Application
	for _, item := range items {
		if item.SiteID == siteID && item.Runtime == "oci" {
			result = append(result, item)
		}
	}
	return result
}

func containerPresetsForPolicy(items []types.ApplicationPreset, policy types.HostingPolicy) []types.ApplicationPreset {
	var result []types.ApplicationPreset
	for _, item := range applicationPresetsForPolicy(items, policy) {
		if item.Runtime == "oci" {
			result = append(result, item)
		}
	}
	return result
}

func applicationGenerationsFor(items []types.ApplicationGeneration, applicationID int64) []types.ApplicationGeneration {
	var result []types.ApplicationGeneration
	for _, item := range items {
		if item.ApplicationID == applicationID {
			result = append(result, item)
		}
	}
	return result
}

func shortImageReference(value string) string {
	if marker := strings.LastIndex(value, "@sha256:"); marker >= 0 && len(value) >= marker+20 {
		return value[:marker] + "@" + value[marker+8:marker+20]
	}
	return value
}

func statusPillClass(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "active", "completed", "ok", "healthy", "in_sync", "ready":
		return "ok"
	case "pending", "queued", "scheduled":
		return "pend"
	case "running", "provisioning", "restoring", "preparing", "validating", "activating", "removing", "deleting":
		return "run"
	case "failed", "discarded", "error", "over_limit", "capability_blocked", "blocked", "delete_failed", "removal failed":
		return "fail"
	default:
		return "susp"
	}
}

func usageMeter(used int, allowed int, hasLimits bool) usageMeterData {
	if !hasLimits {
		return usageMeterData{Percent: "0", Class: "none"}
	}
	if allowed < 0 {
		if used <= 0 {
			return usageMeterData{Percent: "0"}
		}
		percent := used + 1
		if percent > 100 {
			percent = 100
		}
		return usageMeterData{Percent: strconv.Itoa(percent)}
	}
	if allowed == 0 {
		return usageMeterData{Percent: "100", Class: "full"}
	}
	percent := int(math.Ceil((float64(used) / float64(allowed)) * 100))
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}
	class := ""
	if percent >= 100 {
		class = "full"
	} else if percent >= 80 {
		class = "hot"
	}
	return usageMeterData{Percent: strconv.Itoa(percent), Class: class}
}

func diskUsageMeter(summary controlquota.Summary) usageMeterData {
	usedMB := bytesToRoundedMB(summary.Usage.BackupStorageBytes)
	return usageMeter(usedMB, summary.Limits.StorageMB, summary.HasQuota)
}

func activeClass(active bool) string {
	if active {
		return "is-active"
	}
	return ""
}

func formatBadgeCount(value int) string {
	if value <= 0 {
		return ""
	}
	if value > 99 {
		return "99+"
	}
	return strconv.Itoa(value)
}

func initialWorkspaceTitle(title string, role auth.Role) string {
	if role == auth.RoleAdmin {
		return "Subscriptions"
	}
	return title
}

func roleScopeLabel(role auth.Role) string {
	switch role {
	case auth.RoleAdmin:
		return "Provider"
	case auth.RoleReseller:
		return "Reseller"
	default:
		return "Customer"
	}
}

func userInitials(user auth.SessionUser) string {
	if user.Role == auth.RoleAdmin {
		return "RA"
	}
	prefix := strings.TrimSpace(strings.Split(user.Email, "@")[0])
	prefix = strings.ReplaceAll(prefix, ".", " ")
	fields := strings.Fields(prefix)
	if len(fields) >= 2 {
		return strings.ToUpper(string([]rune(fields[0])[0]) + string([]rune(fields[1])[0]))
	}
	runes := []rune(prefix)
	if len(runes) == 0 {
		return "NA"
	}
	if len(runes) == 1 {
		return strings.ToUpper(string(runes[0]))
	}
	return strings.ToUpper(string(runes[:2]))
}

func formatCapacityGB(valueMB int) string {
	return formatGBFromMB(valueMB)
}

func formatCapacityCommitment(committedMB int, capacityMB int) string {
	if committedMB < 0 {
		return "unlimited"
	}
	if capacityMB <= 0 {
		return fmt.Sprintf("%s / 0 GB", formatGBFromMB(committedMB))
	}
	percent := int(math.Round((float64(committedMB) / float64(capacityMB)) * 100))
	return fmt.Sprintf("%s / %s (%d%%)", formatGBFromMB(committedMB), formatGBFromMB(capacityMB), percent)
}

func capacityMeterWidth(committedMB int, capacityMB int) string {
	if committedMB <= 0 {
		return "0"
	}
	if capacityMB <= 0 {
		return "100"
	}
	percent := int(math.Round((float64(committedMB) / float64(capacityMB)) * 100))
	if percent < 1 {
		percent = 1
	}
	if percent > 100 {
		percent = 100
	}
	return strconv.Itoa(percent)
}

func formatUsedDiskGB(quotas []controlquota.Summary) string {
	var usedBytes int64
	for _, quota := range quotas {
		usedBytes += quota.Usage.BackupStorageBytes
	}
	return formatGBFromMB(bytesToRoundedMB(usedBytes))
}

func oversellActiveClass(current string, candidate string) string {
	if strings.EqualFold(current, candidate) {
		return "is-active"
	}
	return ""
}

func oversellPolicyCopy(policy string) string {
	if policy == controlquota.OversellPolicyCap {
		return "assignment is blocked when committed finite disk exceeds capacity."
	}
	return "assignment allowed past capacity; a warning string is returned. Most customers never fill quota."
}

func committedExceedsCapacity(committedMB int, capacityMB int) bool {
	return capacityMB > 0 && committedMB > capacityMB
}

func displayCustomerName(summary controlquota.Summary) string {
	local := strings.TrimSpace(strings.Split(summary.Email, "@")[0])
	if local == "" {
		return "Customer"
	}
	parts := strings.FieldsFunc(local, func(r rune) bool {
		return r == '.' || r == '_' || r == '-' || r == '+'
	})
	for i, part := range parts {
		if part == "" {
			continue
		}
		runes := []rune(strings.ToLower(part))
		runes[0] = []rune(strings.ToUpper(string(runes[0])))[0]
		parts[i] = string(runes)
	}
	if len(parts) == 0 {
		return "Customer"
	}
	return strings.Join(parts, " ")
}

func planPillClass(planName string) string {
	switch strings.ToLower(strings.TrimSpace(planName)) {
	case "business":
		return "np-plan-pill-business"
	case "pro":
		return "np-plan-pill-pro"
	case "starter":
		return "np-plan-pill-starter"
	default:
		return "np-plan-pill-muted"
	}
}

func siteLimitLabel(summary controlquota.Summary) string {
	if summary.HasQuota && summary.Limits.MaxSites >= 0 && summary.Usage.Domains >= summary.Limits.MaxSites {
		return "full"
	}
	return "sites"
}

func formatQuotaCompactCount(used int, allowed int, hasQuota bool) string {
	if !hasQuota {
		return "no plan"
	}
	if allowed < 0 {
		return fmt.Sprintf("%d/unlimited", used)
	}
	return fmt.Sprintf("%d/%d", used, allowed)
}

func databaseLimitReached(subscription types.SubscriptionSummary) bool {
	return subscription.MaxDatabases >= 0 && subscription.DatabasesUsed >= subscription.MaxDatabases
}

func databaseEngineLabel(engine string) string {
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "mariadb", "mysql":
		return "MariaDB"
	case "":
		return "Database"
	default:
		return engine
	}
}

func formatQuotaCompactStorage(summary controlquota.Summary) string {
	used := formatGBFromMB(bytesToRoundedMB(summary.Usage.BackupStorageBytes))
	if !summary.HasQuota {
		return used + "/no plan"
	}
	if summary.Limits.StorageMB < 0 {
		return used + "/unlimited"
	}
	return fmt.Sprintf("%s/%s", used, formatGBFromMB(summary.Limits.StorageMB))
}

func subscriptionStatusLabel(summary controlquota.Summary) string {
	if summary.HasQuota {
		return "Active"
	}
	return "No plan"
}

func subscriptionStatusClass(summary controlquota.Summary) string {
	if summary.HasQuota {
		return "np-status-pill-active"
	}
	return "np-status-pill-muted"
}

func bytesToRoundedMB(value int64) int {
	usedMB := int(value / (1024 * 1024))
	if value > 0 && value%(1024*1024) != 0 {
		usedMB++
	}
	return usedMB
}

func formatGBFromMB(valueMB int) string {
	if valueMB < 0 {
		return "unlimited"
	}
	gb := float64(valueMB) / 1024
	if math.Abs(gb-math.Round(gb)) < 0.05 {
		return fmt.Sprintf("%.0f GB", math.Round(gb))
	}
	if gb > 0 && gb < 0.1 {
		return "0.1 GB"
	}
	return fmt.Sprintf("%.1f GB", gb)
}

func customerGateData(summary controlquota.Summary) map[string]string {
	return map[string]string{
		"user-id":         formatQuotaUserID(summary.UserID),
		"subscription-id": formatQuotaUserID(summary.SubscriptionID),
		"email":           summary.Email,
		"plan-name":       formatSummaryPlanName(summary),
		"has-quota":       formatBool(summary.HasQuota),
		"max-sites":       strconv.Itoa(summary.Limits.MaxSites),
		"sites-used":      strconv.Itoa(summary.Usage.Domains),
		"storage-mb":      strconv.Itoa(summary.Limits.StorageMB),
	}
}

func formatQuotaCount(used int, allowed int, hasQuota bool) string {
	if !hasQuota {
		return fmt.Sprintf("%d / no active subscription", used)
	}
	if allowed < 0 {
		return fmt.Sprintf("%d / unlimited", used)
	}
	return fmt.Sprintf("%d / %d", used, allowed)
}

func formatQuotaStorage(usedBytes int64, allowedMB int, hasQuota bool) string {
	usedMB := usedBytes / (1024 * 1024)
	if usedBytes > 0 && usedBytes%(1024*1024) != 0 {
		usedMB++
	}
	if !hasQuota {
		return fmt.Sprintf("%d MB / no active subscription", usedMB)
	}
	if allowedMB < 0 {
		return fmt.Sprintf("%d MB / unlimited", usedMB)
	}
	return fmt.Sprintf("%d MB / %d MB", usedMB, allowedMB)
}

func formatQuotaLimitMB(allowedMB int, hasQuota bool) string {
	if !hasQuota {
		return "no active subscription"
	}
	if allowedMB < 0 {
		return "unlimited"
	}
	return fmt.Sprintf("%d MB", allowedMB)
}

func formatQuotaPHP(summary controlquota.Summary) string {
	if !summary.HasQuota {
		return "no active subscription"
	}
	children := formatPHPChildrenLimit(summary.Limits.PHPFPMMaxChildren)
	memory := formatPHPMemoryLimit(summary.Limits.PHPMemoryMB)
	if children == "agent default" && memory == "agent default" {
		return "agent defaults"
	}
	return fmt.Sprintf("%s / %s", children, memory)
}

func formatPHPChildrenLimit(value int) string {
	if value < 0 {
		return "agent default"
	}
	return fmt.Sprintf("%d children", value)
}

func formatPHPMemoryLimit(value int) string {
	if value < 0 {
		return "agent default"
	}
	return fmt.Sprintf("%d MB", value)
}

func formatQuotaUserID(id int64) string {
	return fmt.Sprintf("%d", id)
}

func subscriptionCustomerID(summary controlquota.Summary, subscriptions []types.SubscriptionSummary) int64 {
	if summary.SubscriptionID > 0 {
		for _, subscription := range subscriptions {
			if subscription.ID == summary.SubscriptionID && subscription.CustomerID > 0 {
				return subscription.CustomerID
			}
		}
	}
	if summary.UserID > 0 {
		for _, subscription := range subscriptions {
			if subscription.CustomerUserID == summary.UserID && subscription.CustomerID > 0 {
				return subscription.CustomerID
			}
		}
	}
	if summary.Limits.CustomerID > 0 {
		return summary.Limits.CustomerID
	}
	if summary.Usage.CustomerID > 0 {
		return summary.Usage.CustomerID
	}
	return summary.UserID
}

func formatBool(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

func formatPlanID(id int64) string {
	return fmt.Sprintf("%d", id)
}

func formatPlanLimit(value int) string {
	if value < 0 {
		return "unlimited"
	}
	return fmt.Sprintf("%d", value)
}

func formatPlanLimitMB(value int) string {
	if value < 0 {
		return "unlimited"
	}
	const mbPerGB = 1024
	const mbPerTB = mbPerGB * 1024
	if value > 0 && value%mbPerTB == 0 {
		return fmt.Sprintf("%d TB", value/mbPerTB)
	}
	if value > 0 && value%mbPerGB == 0 {
		return fmt.Sprintf("%d GB", value/mbPerGB)
	}
	return fmt.Sprintf("%d MB", value)
}

func formatPlanLimitFormValue(value int) string {
	return fmt.Sprintf("%d", value)
}

func siteResourceLimitMinimum(ceiling int) string {
	if ceiling < 0 {
		return "-1"
	}
	return "0"
}

func siteResourceLimitMaximum(ceiling int) string {
	if ceiling < 0 {
		return ""
	}
	return strconv.Itoa(ceiling)
}

func siteBoundedSettingMinimum(ceiling int) string {
	if ceiling <= 0 {
		return "-1"
	}
	return "1"
}

func siteBoundedSettingMaximum(ceiling int) string {
	if ceiling == 0 {
		return ""
	}
	return strconv.Itoa(ceiling)
}

func defaultValkeyInstance(policy types.HostingPolicy) types.ValkeyInstance {
	bounded := func(value int, limits ...int) int {
		for _, limit := range limits {
			if limit >= 0 && value > limit {
				value = limit
			}
		}
		return value
	}
	return types.ValkeyInstance{
		DesiredState:       "enabled",
		MemoryMB:           bounded(64, policy.Resources.ValkeyMemoryMB, policy.Valkey.MemoryMB),
		MaxClients:         bounded(64, policy.Valkey.MaxClients),
		IdleTimeoutSeconds: bounded(300, policy.Valkey.IdleTimeoutSeconds),
		CPUPercent:         bounded(25, policy.Valkey.CPUPercent, policy.Resources.CPUPercent),
		ProcessLimit:       bounded(64, policy.Valkey.ProcessLimit, policy.Resources.MaxTasks),
	}
}

func formatPlanPriceCents(value sql.NullInt64) string {
	if !value.Valid {
		return ""
	}
	return fmt.Sprintf("%d", value.Int64)
}

func formatPlanStatus(plan controlquota.Plan) string {
	if plan.IsActive {
		return "active"
	}
	return "inactive"
}

func oppositePlanStatus(plan controlquota.Plan) string {
	if plan.IsActive {
		return "false"
	}
	return "true"
}

func planStatusAction(plan controlquota.Plan) string {
	if plan.IsActive {
		return "Deactivate plan"
	}
	return "Activate plan"
}

func oppositeCustomerStatus(customer types.Customer) string {
	if customer.Status == "active" {
		return "suspended"
	}
	return "active"
}

func customerStatusAction(customer types.Customer) string {
	if customer.Status == "active" {
		return "Suspend"
	}
	return "Activate"
}

func isSiteRetryNotice(notice string) bool { return strings.Contains(notice, "first website") }

func formatPlanBool(value bool) string {
	if value {
		return "yes"
	}
	return "no"
}

func formatPlanPHP(plan controlquota.Plan) string {
	children := formatPHPChildrenLimit(plan.PHPFPMMaxChildren)
	memory := formatPHPMemoryLimit(plan.PHPMemoryMB)
	if children == "agent default" && memory == "agent default" {
		return "agent defaults"
	}
	return fmt.Sprintf("%s / %s", children, memory)
}

func settingsPrimaryPlan(plans []controlquota.Plan) (controlquota.Plan, bool) {
	for _, plan := range plans {
		if plan.IsActive {
			return plan, true
		}
	}
	if len(plans) > 0 {
		return plans[0], true
	}
	return controlquota.Plan{}, false
}

func settingsDefaultPHPVersion(plans []controlquota.Plan) string {
	allowlist := settingsPHPAllowlist(plans)
	for _, candidate := range strings.Split(allowlist, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate != "" {
			return candidate
		}
	}
	return "agent default"
}

func settingsPHPAllowlist(plans []controlquota.Plan) string {
	if plan, ok := settingsPrimaryPlan(plans); ok && strings.TrimSpace(plan.PHPAllowlist) != "" {
		return strings.TrimSpace(plan.PHPAllowlist)
	}
	return "8.3,8.2"
}

func settingsPHPFPM(plans []controlquota.Plan) string {
	if plan, ok := settingsPrimaryPlan(plans); ok {
		return formatPlanPHP(plan)
	}
	return "agent defaults"
}

func settingsBackupRetention(plans []controlquota.Plan) string {
	if plan, ok := settingsPrimaryPlan(plans); ok {
		if plan.BackupRetentionDays < 0 {
			return "unlimited"
		}
		return fmt.Sprintf("%d days", plan.BackupRetentionDays)
	}
	return "30 days"
}

func settingsBackupLimits(plans []controlquota.Plan) string {
	if plan, ok := settingsPrimaryPlan(plans); ok {
		return fmt.Sprintf("%s backups / %s", formatPlanLimit(plan.MaxBackups), formatPlanLimitMB(plan.BackupStorageMB))
	}
	return "plan defaults"
}

func settingsSSHAccess(plans []controlquota.Plan) string {
	if plan, ok := settingsPrimaryPlan(plans); ok && plan.AllowSSH {
		return "allowed by active plan"
	}
	return "disabled by default"
}

func settingsCapacitySummary(value int) string {
	if value <= 0 {
		return "Not configured"
	}
	return formatCapacityGB(value) + " configured"
}

func formatCommittedDisk(value int) string {
	if value < 0 {
		return "unlimited"
	}
	return fmt.Sprintf("%d MB", value)
}

func formatSettingsCapacity(value int) string {
	return fmt.Sprintf("%d", value)
}

func formatSummaryPlanName(summary controlquota.Summary) string {
	if !summary.HasQuota || summary.PlanName == "" {
		return "No active subscription"
	}
	return summary.PlanName
}

func displayCustomer(customer types.Customer) string {
	if strings.TrimSpace(customer.DisplayName) != "" {
		return customer.DisplayName
	}
	if strings.TrimSpace(customer.Company) != "" {
		return customer.Company
	}
	return customer.Email
}

func customerStatusClass(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "active":
		return "np-status-pill-active"
	case "suspended":
		return "np-status-pill-pend"
	default:
		return "np-status-pill-fail"
	}
}

func customerLoginMode(customer types.Customer) string {
	if customer.LoginUserID > 0 {
		return "login enabled"
	}
	return "contact only"
}

func countCustomerSubscriptions(customerID int64, subscriptions []types.SubscriptionSummary) int {
	count := 0
	for _, subscription := range subscriptions {
		if subscription.CustomerID == customerID {
			count++
		}
	}
	return count
}

func subscriptionSelectLabel(subscription types.SubscriptionSummary) string {
	name := strings.TrimSpace(subscription.SubscriptionName)
	if name == "" {
		name = "Subscription " + formatQuotaUserID(subscription.ID)
	}
	owner := strings.TrimSpace(subscription.CustomerName)
	if owner == "" {
		owner = subscription.CustomerEmail
	}
	return fmt.Sprintf("%s - %s (%s)", owner, name, subscription.PlanName)
}

func formatReconcileSites(run dashboard.ReconciliationRun) string {
	return fmt.Sprintf("%d / %d", run.SitesOK, run.SitesTotal)
}

func formatJobID(id int64) string {
	return fmt.Sprintf("%d", id)
}

func canRestoreBackup(backup dashboard.Backup) bool {
	return backup.ID > 0 && backup.Status == "active" && backup.ArchivePath != ""
}

func roleLabel(role auth.Role) string {
	switch role {
	case auth.RoleAdmin:
		return "Admin"
	case auth.RoleReseller:
		return "Reseller"
	case auth.RoleClient:
		return "Client"
	default:
		return "User"
	}
}

func roleScope(role auth.Role) string {
	switch role {
	case auth.RoleReseller:
		return "Customer portfolio"
	case auth.RoleClient:
		return "Hosting account"
	default:
		return "Account"
	}
}

func errorMessages(messages ...string) []string {
	visible := make([]string, 0, len(messages))
	for _, message := range messages {
		if message != "" {
			visible = append(visible, message)
		}
	}
	return visible
}

// noticeKindClass maps a notice severity onto the shipped status vocabulary so
// success, warning and failure are visually distinct instead of all-green.
// noticeKindClass returns the complete class name on purpose: the CSS build
// scans source for whole class strings, so a fragment assembled at render time
// would be stripped from the stylesheet.
func noticeKindClass(kind dashboard.NoticeKind) string {
	switch kind {
	case dashboard.NoticeError:
		return "np-notice-fail"
	case dashboard.NoticeWarning:
		return "np-notice-pend"
	case dashboard.NoticeInfo:
		return "np-notice-run"
	default:
		return "np-notice-ok"
	}
}

// noticeRole promotes failures to an assertive live region; successes stay
// polite so a screen reader is not interrupted by routine confirmations.
func noticeRole(kind dashboard.NoticeKind) string {
	if kind == dashboard.NoticeError {
		return "alert"
	}
	return "status"
}

func noticeKindIcon(kind dashboard.NoticeKind) string {
	switch kind {
	case dashboard.NoticeError, dashboard.NoticeWarning:
		return "triangle-alert"
	default:
		return "shield-check"
	}
}

// accountLabel names who is signed in. Under support view it names the customer
// being managed, because that is the identity the panel is acting with.
func accountLabel(user auth.SessionUser, view WorkspaceView) string {
	if view.SupportCustomerID > 0 && strings.TrimSpace(view.SupportCustomerName) != "" {
		return view.SupportCustomerName
	}
	if local, _, ok := strings.Cut(user.Email, "@"); ok && local != "" {
		return local
	}
	return user.Email
}

func accountRoleLabel(user auth.SessionUser, view WorkspaceView) string {
	if view.SupportCustomerID > 0 {
		return "Support view · acting as customer"
	}
	switch user.Role {
	case auth.RoleAdmin:
		return "Administrator"
	case auth.RoleReseller:
		return "Reseller"
	default:
		return "Customer"
	}
}

// restoreConfirmation spells out what a restore replaces. Restore is the most
// destructive action a tenant can trigger, and this table offered it as a
// single unguarded click.
func restoreConfirmation(backup dashboard.Backup) string {
	target := strings.TrimSpace(backup.TargetName)
	if target == "" {
		target = "this website"
	}
	return "Restore " + target + " from the " + formatTime(backup.CreatedAt) +
		" recovery point? Current files and database state may be replaced."
}

// restoreUnavailableLabel replaces a bare dash with the reason the action is
// missing, so an operator is not left guessing why a row cannot be restored.
func restoreUnavailableLabel(backup dashboard.Backup) string {
	if strings.TrimSpace(backup.ArchivePath) == "" {
		return "No archive"
	}
	return "Not restorable"
}

func restoreUnavailableReason(backup dashboard.Backup) string {
	if strings.TrimSpace(backup.ArchivePath) == "" {
		return "This backup has no stored archive to restore from."
	}
	return "Only a completed backup can be restored; this one is " + backup.Status + "."
}

// These pages need document-owned scripts, unique shell forms, or refresh metadata.
func workspaceRequiresDocument(view WorkspaceView) bool {
	return false
}

func boolAttr(value bool) string {
	return formatBool(value)
}

func fileEntryEditURL(view WorkspaceView, siteID int64, entry types.FileEntry) string {
	if !entry.Editable {
		return ""
	}
	return fileEntryPath(view, siteID, "edit", entry.Path)
}

func formatUptime(seconds int64) string {
	if seconds <= 0 {
		return "Unknown"
	}
	days := seconds / 86400
	hours := (seconds % 86400) / 3600
	minutes := (seconds % 3600) / 60
	switch {
	case days > 0:
		return fmt.Sprintf("%dd %dh", days, hours)
	case hours > 0:
		return fmt.Sprintf("%dh %dm", hours, minutes)
	default:
		if minutes == 0 {
			minutes = 1
		}
		return fmt.Sprintf("%dm", minutes)
	}
}

func pulseMemoryPercent(inv *types.ServerInventory) int {
	if inv == nil || inv.Memory.TotalBytes <= 0 {
		return 0
	}
	used := inv.Memory.TotalBytes - inv.Memory.AvailableBytes
	if used < 0 {
		used = 0
	}
	if used > inv.Memory.TotalBytes {
		used = inv.Memory.TotalBytes
	}
	pct := int(math.Round((float64(used) / float64(inv.Memory.TotalBytes)) * 100))
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

func pulseRootFilesystem(inv *types.ServerInventory) (types.FilesystemState, bool) {
	if inv == nil || len(inv.Filesystems) == 0 {
		return types.FilesystemState{}, false
	}
	for _, fs := range inv.Filesystems {
		if fs.Mountpoint == "/" {
			return fs, true
		}
	}
	return inv.Filesystems[0], true
}

func pulseDiskPercent(inv *types.ServerInventory) int {
	fs, ok := pulseRootFilesystem(inv)
	if !ok || fs.TotalBytes <= 0 {
		return 0
	}
	used := fs.TotalBytes - fs.AvailableBytes
	if used < 0 {
		used = 0
	}
	if used > fs.TotalBytes {
		used = fs.TotalBytes
	}
	pct := int(math.Round((float64(used) / float64(fs.TotalBytes)) * 100))
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

func pulseLoadLabel(inv *types.ServerInventory) string {
	if inv == nil || len(inv.LoadAverage) == 0 {
		return "Unavailable"
	}
	if inv.CPUCount > 0 {
		return fmt.Sprintf("%.2f (%d CPU)", inv.LoadAverage[0], inv.CPUCount)
	}
	return fmt.Sprintf("%.2f", inv.LoadAverage[0])
}

type cockpitServiceStatus struct {
	ID    string
	Label string
	State string
	Tone  string
}

func cockpitServicePill(label, id string, byID map[string]types.ManagedService, phpByID map[string]types.PHPHandlerState) cockpitServiceStatus {
	if svc, ok := byID[id]; ok {
		if !svc.Available {
			return cockpitServiceStatus{ID: id, Label: label, State: "Unavailable", Tone: "susp"}
		}
		if (svc.Result != "" && svc.Result != "success") || svc.ActiveState == "failed" {
			return cockpitServiceStatus{ID: id, Label: label, State: "Failed", Tone: "fail"}
		}
		if svc.ActiveState == "active" {
			return cockpitServiceStatus{ID: id, Label: label, State: "Running", Tone: "ok"}
		}
		return cockpitServiceStatus{ID: id, Label: label, State: "Stopped", Tone: "pend"}
	}
	if handler, ok := phpByID[id]; ok {
		state := strings.ToLower(strings.TrimSpace(handler.State))
		if state == "active" || state == "running" {
			return cockpitServiceStatus{ID: id, Label: label, State: "Running", Tone: "ok"}
		}
		if state == "failed" {
			return cockpitServiceStatus{ID: id, Label: label, State: "Failed", Tone: "fail"}
		}
		if state != "" {
			return cockpitServiceStatus{ID: id, Label: label, State: handler.State, Tone: "pend"}
		}
	}
	return cockpitServiceStatus{ID: id, Label: label, State: "Unknown", Tone: "susp"}
}

func cockpitCoreServices(inv *types.ServerInventory) []cockpitServiceStatus {
	byID := make(map[string]types.ManagedService)
	phpByID := make(map[string]types.PHPHandlerState)
	if inv != nil {
		for _, svc := range inv.Services {
			byID[strings.ToLower(strings.TrimSpace(svc.ID))] = svc
		}
		for _, h := range inv.PHPHandlers {
			key := strings.ToLower(strings.TrimSpace(h.ServiceID))
			if key != "" {
				phpByID[key] = h
			}
			if h.Version != "" {
				phpByID["php-"+strings.TrimSpace(h.Version)] = h
			}
		}
	}
	dbID := "mariadb"
	if _, ok := byID["database"]; ok && byID["mariadb"].ID == "" {
		dbID = "database"
	}
	return []cockpitServiceStatus{
		cockpitServicePill("Web", "web", byID, phpByID),
		cockpitServicePill("Database", dbID, byID, phpByID),
		cockpitServicePill("DNS", "dns", byID, phpByID),
		cockpitServicePill("Mail", "mail", byID, phpByID),
		cockpitServicePill("PHP 8.3", "php-8.3", byID, phpByID),
		cockpitServicePill("PHP 8.4", "php-8.4", byID, phpByID),
		cockpitServicePill("PHP 8.5", "php-8.5", byID, phpByID),
	}
}

type cockpitAttentionItem struct {
	Kind        string
	ID          string
	Title       string
	Detail      string
	ActionLabel string
	ActionURL   string
	Severity    string
	Tone        string
}

func cockpitNeedsAttention(data dashboard.Data, view WorkspaceView) []cockpitAttentionItem {
	const maxItems = 6
	items := make([]cockpitAttentionItem, 0, maxItems)
	for _, issue := range view.Operations.Issues {
		if len(items) >= maxItems {
			return items
		}
		detail := strings.TrimSpace(issue.Target)
		if summary := strings.TrimSpace(issue.Summary); summary != "" {
			if detail != "" {
				detail += " · " + summary
			} else {
				detail = summary
			}
		}
		items = append(items, cockpitAttentionItem{
			Kind:     "issue",
			ID:       formatJobID(issue.ID),
			Title:    issue.Title,
			Detail:   detail,
			Severity: operationsStateLabel(issue.State),
			Tone:     operationsIssueTone(issue.Severity),
		})
	}
	for _, site := range sitesInDomainOrder(sitesForCustomer(data.Sites, view.SupportCustomerID)) {
		if len(items) >= maxItems {
			return items
		}
		health := siteHealthOf(site)
		if !health.NeedsAttention() {
			continue
		}
		for _, issue := range health.Issues {
			if len(items) >= maxItems {
				return items
			}
			items = append(items, cockpitAttentionItem{
				Kind:        "site",
				Title:       site.Domain + ": " + issue.Title,
				Detail:      issue.Detail,
				ActionLabel: displayFallback(issue.Action, "Open"),
				ActionURL:   workspacePath(view, issue.ActionTo),
				Severity:    displayFallback(issue.Severity.Label(), "warning"),
				Tone:        issue.Severity.Class(),
			})
		}
	}
	pressure := capacityPressure(subscriptionsForCustomer(data.Subscriptions, view.SupportCustomerID))
	for _, p := range pressure.Items {
		if len(items) >= maxItems {
			return items
		}
		items = append(items, cockpitAttentionItem{
			Kind:        "capacity",
			Title:       p.Name + " capacity",
			Detail:      p.Label + " (" + p.PlanName + ")",
			ActionLabel: "Review",
			ActionURL:   subscriptionUsagePath(p.SubscriptionID, canOpenSubscriptionDetails(view), view),
			Severity:    displayFallback(p.Severity.Label(), "warning"),
			Tone:        p.Severity.Class(),
		})
	}
	return items
}

func siteQuickToolURL(siteID int64, tool string, view WorkspaceView) string {
	if tool == "" || tool == "open" {
		return workspacePath(view, "/sites/"+formatJobID(siteID))
	}
	return domainToolURL(siteID, tool, view)
}

func pulsePillClass(tone string) string {
	switch tone {
	case "ok":
		return "np-pill-ok"
	case "pend":
		return "np-pill-pend"
	case "run":
		return "np-pill-run"
	case "fail":
		return "np-pill-fail"
	default:
		return "np-pill-susp"
	}
}

func sidebarAttention(data dashboard.Data, view WorkspaceView) Attention {
	var a Attention
	for _, issue := range view.Operations.Issues {
		if strings.EqualFold(issue.State, "resolved") {
			continue
		}
		if strings.EqualFold(issue.Severity, "critical") || strings.EqualFold(issue.Severity, "error") || strings.EqualFold(issue.Severity, "fatal") {
			a.Critical++
		} else {
			a.Warning++
		}
	}
	for _, item := range cockpitNeedsAttention(data, view) {
		if item.Kind == "issue" {
			continue
		}
		if item.Tone == "fail" {
			a.Critical++
		} else if item.Tone == "pend" {
			a.Warning++
		}
	}
	if a.Critical == 0 && a.Warning == 0 && view.Operations.Counts.OpenIssues > 0 {
		a.Warning = view.Operations.Counts.OpenIssues
	}
	return a
}

func showSubscriptionOnboardingDrawer(user auth.SessionUser, actions DashboardActions, view WorkspaceView) bool {
	return (user.Role == auth.RoleAdmin || user.Role == auth.RoleReseller) &&
		view.SupportCustomerID == 0 &&
		actions.CanManageQuotas &&
		(view.Route == "dashboard" || view.Route == "subscriptions" || view.Route == "customer-detail")
}

func planDefaultPHPVersion(plan controlquota.Plan, capabilities types.RuntimeCapabilities) string {
	version, _ := controlquota.ResolveReadyPHPVersion(controlquota.Limits{
		PHPAllowlist:      plan.PHPAllowlist,
		DefaultPHPVersion: plan.DefaultPHPVersion,
	}, "", controlquota.ReadyPHPVersions(capabilities))
	return version
}

func formatOnboardingPlanPrice(value sql.NullInt64) string {
	if !value.Valid {
		return "Reference price not set"
	}
	return fmt.Sprintf("$%.2f / mo", float64(value.Int64)/100)
}

func yesNoLabel(value bool) string {
	if value {
		return "Included"
	}
	return "Not included"
}

func firstActivePlan(plans []controlquota.Plan) (controlquota.Plan, bool) {
	for _, plan := range plans {
		if plan.IsActive {
			return plan, true
		}
	}
	return controlquota.Plan{}, false
}

func onboardingInitialOwnerLabel(customers []types.Customer, selectedID int64) string {
	if selectedID > 0 {
		if customer, ok := customerByID(customers, selectedID); ok {
			return displayCustomer(customer) + " · " + customer.Email
		}
	}
	return "Select a customer"
}

func onboardingInitialSSLLabel(plan controlquota.Plan, hasPlan bool) string {
	if !hasPlan {
		return "—"
	}
	if plan.AllowTLS {
		return "Let's Encrypt SSL"
	}
	return "Not included in plan"
}

func onboardingInitialPHPLabel(plan controlquota.Plan, hasPlan bool, capabilities types.RuntimeCapabilities) string {
	if !hasPlan {
		return "Select a plan"
	}
	if version := planDefaultPHPVersion(plan, capabilities); version != "" {
		return version
	}
	return "Unavailable"
}
