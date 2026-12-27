package types

import (
	"encoding/json"
	"errors"
	"github.com/nakroteck/nakpanel/internal/hostpg"
	"time"
)

type Request struct {
	Op   string          `json:"op"`
	ID   string          `json:"id"`
	Data json.RawMessage `json:"data"`
}

type Response struct {
	ID        string          `json:"id"`
	OK        bool            `json:"ok"`
	Data      json.RawMessage `json:"data,omitempty"`
	Error     string          `json:"error,omitempty"`
	ErrorCode string          `json:"error_code,omitempty"`
}

const ErrorACMEChallengePending = "acme_challenge_pending"

var ErrACMEChallengePending = errors.New("ACME challenge is not publicly reachable yet")

const ErrorSiteFilesBusy = "site_files_busy"

var ErrSiteFilesBusy = errors.New("website files busy")

const (
	OpPing                       = "ping"
	OpReloadService              = "reload_service"
	OpCreateSystemUser           = "create_system_user"
	OpCreateSite                 = "create_site"
	OpIssueCert                  = "issue_cert"
	OpInstallCustomCert          = "install_custom_cert"
	OpCreateDatabase             = "create_database"
	OpCreateBackup               = "create_backup"
	OpDeleteBackup               = "delete_backup"
	OpRestoreBackup              = "restore_backup"
	OpConfigureWebmail           = "configure_webmail"
	OpConfigureDNSZone           = "configure_dns_zone"
	OpReconcileSystem            = "reconcile_system"
	OpSetHostingState            = "set_hosting_state"
	OpApplySiteRuntime           = "apply_site_runtime"
	OpCollectUsage               = "collect_usage"
	OpRuntimeCapabilities        = "runtime_capabilities"
	OpListFiles                  = "list_files"
	OpSearchFiles                = "search_files"
	OpReadFile                   = "read_file"
	OpWriteFile                  = "write_file"
	OpCreateFileEntry            = "create_file_entry"
	OpCopyFiles                  = "copy_files"
	OpMoveFiles                  = "move_files"
	OpDeleteFiles                = "delete_files"
	OpArchiveFiles               = "archive_files"
	OpExtractArchive             = "extract_archive"
	OpSetFileMode                = "set_file_mode"
	OpImportFileTransfer         = "import_file_transfer"
	OpExportFileTransfer         = "export_file_transfer"
	OpEnsureSubscriptionAccount  = "ensure_subscription_account"
	OpApplyScheduledTasks        = "apply_scheduled_tasks"
	OpConfigureMail              = "configure_mail"
	OpCollectMailQueue           = "collect_mail_queue"
	OpGetMailStatus              = "get_mail_status"
	OpMigrateSubscriptionAccount = "migrate_subscription_account"
	OpCleanupLegacyHomes         = "cleanup_legacy_homes"
	OpTeardownSubscription       = "teardown_subscription"
	OpEnsureFTPS                 = "ensure_ftps"
	OpFTPSStatus                 = "ftps_status"
	OpReadSiteLog                = "read_site_log"
	OpRunScheduledTask           = "run_scheduled_task"
	OpEnsureValkey               = "ensure_valkey"
	OpValkeyStatus               = "valkey_status"
	OpEnsureGitRepository        = "ensure_git_repository"
	OpEnsureProtectedDirectories = "ensure_protected_directories"
	OpRunStagingOperation        = "run_staging_operation"
	OpDeployPHPRelease           = "deploy_php_release"
	OpRollbackPHPRelease         = "rollback_php_release"
	OpReconcilePHPApplication    = "reconcile_php_application"
	OpReconcilePHPWorkers        = "reconcile_php_workers"
	OpRunWordPress               = "run_wordpress"
)

type TeardownSubscriptionReq struct {
	HostingPG           []hostpg.Target         `json:"hosting_postgresql,omitempty"`
	SubscriptionID      int64                   `json:"subscription_id"`
	Username            string                  `json:"username"`
	HomePath            string                  `json:"home_path"`
	SiteIDs             []int64                 `json:"site_ids,omitempty"`
	Domains             []string                `json:"domains"`
	Databases           []TeardownDatabase      `json:"databases,omitempty"`
	MailDomains         []string                `json:"mail_domains,omitempty"`
	Mailboxes           []string                `json:"mailboxes,omitempty"`
	WebmailHosts        []string                `json:"webmail_hosts,omitempty"`
	DNSZones            []string                `json:"dns_zones,omitempty"`
	TaskIDs             []int64                 `json:"task_ids,omitempty"`
	StagingOperationIDs []int64                 `json:"staging_operation_ids,omitempty"`
	PHPApplicationIDs   []int64                 `json:"php_application_ids,omitempty"`
	PHPWorkerIDs        []int64                 `json:"php_worker_ids,omitempty"`
	PHPDeployments      []TeardownPHPDeployment `json:"php_deployments,omitempty"`
	ValkeyPresent       bool                    `json:"valkey_present,omitempty"`
}

// TeardownDatabase is a MariaDB database and the login that belongs to it.
type TeardownDatabase struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Principal string `json:"principal"`
}

type TeardownPHPDeployment struct {
	SiteID       int64 `json:"site_id"`
	DeploymentID int64 `json:"deployment_id"`
}

type TeardownSubscriptionResult struct {
	Removed []string `json:"removed"`
}

type FileKind string

const (
	FileKindFile      FileKind = "file"
	FileKindDirectory FileKind = "directory"
	FileKindSymlink   FileKind = "symlink"
)

type FileEntry struct {
	Path         string    `json:"path"`
	Name         string    `json:"name"`
	Kind         FileKind  `json:"kind"`
	Size         int64     `json:"size"`
	Mode         uint32    `json:"mode"`
	ModifiedAt   time.Time `json:"modified_at"`
	Owner        string    `json:"owner"`
	Group        string    `json:"group"`
	Editable     bool      `json:"editable"`
	Downloadable bool      `json:"downloadable"`
	Writable     bool      `json:"writable"`
	Renamable    bool      `json:"renamable"`
	Deletable    bool      `json:"deletable"`
	Chmod        bool      `json:"chmod"`
	Archive      bool      `json:"archive"`
}

// FileSiteRef is populated by the control plane after it has authorized the
// site. The agent validates it again and derives the document root; browsers
// never provide filesystem roots.
type FileSiteRef struct {
	SiteID   int64  `json:"site_id"`
	Username string `json:"username"`
	Domain   string `json:"domain"`
}

type FileListReq struct {
	SiteID   int64  `json:"site_id"`
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Path     string `json:"path"`
	Page     int    `json:"page"`
	PerPage  int    `json:"per_page"`
	Sort     string `json:"sort"`
	Order    string `json:"order"`
}

type FileListResult struct {
	Path        string      `json:"path"`
	Entries     []FileEntry `json:"entries"`
	Directories []FileEntry `json:"directories"`
	Total       int         `json:"total"`
	Page        int         `json:"page"`
	PerPage     int         `json:"per_page"`
}

type FileSearchReq struct {
	SiteID   int64  `json:"site_id"`
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Path     string `json:"path"`
	Query    string `json:"query"`
	Limit    int    `json:"limit"`
	Sort     string `json:"sort"`
	Order    string `json:"order"`
}

type FileSearchResult struct {
	Entries   []FileEntry `json:"entries"`
	Truncated bool        `json:"truncated"`
}

type FileReadReq struct {
	SiteID   int64  `json:"site_id"`
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Path     string `json:"path"`
}

type FileReadResult struct {
	Path     string `json:"path"`
	Content  string `json:"content"`
	SHA256   string `json:"sha256"`
	Mode     uint32 `json:"mode"`
	ReadOnly bool   `json:"read_only"`
}

type FileWriteReq struct {
	SiteID         int64  `json:"site_id"`
	Username       string `json:"username"`
	Domain         string `json:"domain"`
	Path           string `json:"path"`
	Content        string `json:"content"`
	ExpectedSHA256 string `json:"expected_sha256"`
}

type FileCreateReq struct {
	SiteID   int64    `json:"site_id"`
	Username string   `json:"username"`
	Domain   string   `json:"domain"`
	Path     string   `json:"path"`
	Kind     FileKind `json:"kind"`
}

type FileBatchReq struct {
	SiteID      int64    `json:"site_id"`
	Username    string   `json:"username"`
	Domain      string   `json:"domain"`
	Paths       []string `json:"paths"`
	Destination string   `json:"destination"`
	NewName     string   `json:"new_name,omitempty"`
	Overwrite   bool     `json:"overwrite"`
}

type FileArchiveReq struct {
	SiteID      int64    `json:"site_id"`
	Username    string   `json:"username"`
	Domain      string   `json:"domain"`
	Paths       []string `json:"paths"`
	Destination string   `json:"destination"`
}

type FileExtractReq struct {
	SiteID      int64  `json:"site_id"`
	Username    string `json:"username"`
	Domain      string `json:"domain"`
	Path        string `json:"path"`
	Destination string `json:"destination"`
	Overwrite   bool   `json:"overwrite"`
}

type FileModeReq struct {
	SiteID    int64  `json:"site_id"`
	Username  string `json:"username"`
	Domain    string `json:"domain"`
	Path      string `json:"path"`
	Mode      uint32 `json:"mode"`
	Recursive bool   `json:"recursive"`
}

type FileTransferImportReq struct {
	MigrationSHA256 string `json:"migration_sha256,omitempty"`
	BackupRecovery  bool   `json:"backup_recovery,omitempty"`
	SiteID          int64  `json:"site_id"`
	Username        string `json:"username"`
	Domain          string `json:"domain"`
	TransferToken   string `json:"transfer_token"`
	Destination     string `json:"destination"`
	Overwrite       bool   `json:"overwrite"`
}

type FileTransferExportReq struct {
	SiteID   int64  `json:"site_id"`
	Username string `json:"username"`
	Domain   string `json:"domain"`
	Path     string `json:"path"`
}

type FileTransferResult struct {
	TransferToken string    `json:"transfer_token"`
	Name          string    `json:"name"`
	Size          int64     `json:"size"`
	ModifiedAt    time.Time `json:"modified_at"`
}

type FileMutationResult struct {
	Paths []string `json:"paths"`
}

type CreateSiteReq struct {
	IncludeWWW        bool               `json:"include_www,omitempty"`
	SecureWithSSL     bool               `json:"secure_with_ssl,omitempty"`
	RequestedByUserID int64              `json:"-"`
	SiteID            int64              `json:"site_id,omitempty"`
	ParentSiteID      int64              `json:"parent_site_id,omitempty"`
	SubscriptionID    int64              `json:"subscription_id"`
	Username          string             `json:"username"`
	Domain            string             `json:"domain"`
	PHPVersion        string             `json:"php_version"`
	Docroot           string             `json:"docroot"`
	SharedAccount     bool               `json:"shared_account,omitempty"`
	Limits            SiteResourceLimits `json:"limits"`
}

// WebDelivery is fixed when the site is created. The zero value uses the PHP application.
type WebDelivery struct {
	Mode   string `json:"mode,omitempty"`
	Target string `json:"target,omitempty"`
}

// DomainTools restricts the workspaces for names with no PHP application.
// PHP sites have the full workspace, with individual plan and role checks.
func (d WebDelivery) DomainTools(files bool) []string {
	if d.Mode == "" {
		return nil
	}
	tools := []string{"overview", "hosting"}
	if !d.NoWebsite() {
		tools = append(tools, "ssl")
		if !d.Redirect() {
			if files {
				tools = append(tools, "files")
			}
			tools = append(tools, "git", "logs", "backups")
		}
	}
	tools = append(tools, "dns")
	if d.Mode != "dns" && !d.Redirect() {
		tools = append(tools, "mail")
	}
	return append(tools, "api")
}
func (d WebDelivery) NoWebsite() bool { return d.Mode == "dns" || d.Mode == "mail" }
func (d WebDelivery) Redirect() bool  { return d.Mode == "alias" || d.Mode == "forward" }

type SiteResourceLimits struct {
	Delivery                WebDelivery `json:"delivery"`
	DiskQuotaMB             int         `json:"disk_quota_mb"`
	PHPFPMMaxChildren       int         `json:"php_max_children"`
	PHPMemoryMB             int         `json:"php_memory_mb"`
	PHPFPMMaxRequests       int         `json:"php_fpm_max_requests,omitempty"`
	PHPMaxExecutionSeconds  int         `json:"php_max_execution_seconds,omitempty"`
	PHPMaxInputSeconds      int         `json:"php_max_input_seconds,omitempty"`
	PHPPostMaxMB            int         `json:"php_post_max_mb,omitempty"`
	PHPUploadMaxMB          int         `json:"php_upload_max_mb,omitempty"`
	PHPDisplayErrors        bool        `json:"php_display_errors,omitempty"`
	PHPLogErrors            bool        `json:"php_log_errors,omitempty"`
	PHPAllowURLFOpen        bool        `json:"php_allow_url_fopen,omitempty"`
	PHPExecEnabled          bool        `json:"php_exec_enabled,omitempty"`
	RequestRatePerSecond    int         `json:"request_rate_per_second,omitempty"`
	RequestBurst            int         `json:"request_burst,omitempty"`
	MaxConnections          int         `json:"max_connections,omitempty"`
	StaticCache             bool        `json:"static_cache,omitempty"`
	FastCGIMicrocache       bool        `json:"fastcgi_microcache,omitempty"`
	RequestBodyLimitMB      int         `json:"request_body_limit_mb,omitempty"`
	Compression             bool        `json:"compression,omitempty"`
	CacheTTLSeconds         int         `json:"cache_ttl_seconds,omitempty"`
	ConnectTimeoutSeconds   int         `json:"connect_timeout_seconds,omitempty"`
	ReadTimeoutSeconds      int         `json:"read_timeout_seconds,omitempty"`
	RequestFilter           string      `json:"request_filter,omitempty"`
	SecurityHeaderPreset    string      `json:"security_header_preset,omitempty"`
	IndexFiles              string      `json:"index_files,omitempty"`
	PreferredDomain         string      `json:"preferred_domain,omitempty"`
	AllowedCIDRs            string      `json:"allowed_cidrs,omitempty"`
	ErrorDocument404        string      `json:"error_document_404,omitempty"`
	ErrorDocument50X        string      `json:"error_document_50x,omitempty"`
	PHPFPMMode              string      `json:"php_fpm_mode,omitempty"`
	PHPFPMIdleTimeoutSecs   int         `json:"php_fpm_idle_timeout_seconds,omitempty"`
	PHPRequestTerminateSecs int         `json:"php_request_terminate_timeout_seconds,omitempty"`
	PHPOPcacheEnabled       bool        `json:"php_opcache_enabled,omitempty"`
	PHPOPcacheMemoryMB      int         `json:"php_opcache_memory_mb,omitempty"`
}

type ReloadServiceReq struct {
	Name string `json:"name"`
}

type DBEngine string

const (
	EngineMariaDB DBEngine = "mariadb"
	EngineMySQL   DBEngine = "mysql"
	EnginePgSQL   DBEngine = "pgsql"
)

type CreateDatabaseReq struct {
	DatabaseID             int64    `json:"database_id,omitempty"`
	IdempotencyScope       string   `json:"-"`
	IdempotencyKey         string   `json:"-"`
	IdempotencyFingerprint string   `json:"-"`
	SubscriptionID         int64    `json:"subscription_id"`
	SiteID                 int64    `json:"site_id,omitempty"`
	Engine                 DBEngine `json:"engine"`
	DBName                 string   `json:"db_name"`
	DBUser                 string   `json:"db_user"`
	Password               string   `json:"password"`
}

type CertIssuer string

const (
	CertIssuerLocalSelfSigned CertIssuer = "local-self-signed"
	CertIssuerACME            CertIssuer = "acme"
	CertIssuerCustom          CertIssuer = "custom"
)

type IssueCertReq struct {
	WildcardAllowed bool               `json:"wildcard_allowed,omitempty"`
	ReuseExisting   bool               `json:"reuse_existing,omitempty"`
	SiteID          int64              `json:"site_id,omitempty"`
	Username        string             `json:"username"`
	Domain          string             `json:"domain"`
	PHPVersion      string             `json:"php_version"`
	Issuer          CertIssuer         `json:"issuer"`
	SharedAccount   bool               `json:"shared_account,omitempty"`
	Limits          SiteResourceLimits `json:"limits"`
}

type IssueCertResult struct {
	Domain    string     `json:"domain"`
	Issuer    CertIssuer `json:"issuer"`
	CertPath  string     `json:"cert_path"`
	KeyPath   string     `json:"key_path"`
	ExpiresAt time.Time  `json:"expires_at"`
}

// InstallCustomCertReq is sent only across the privileged local agent socket.
// River job arguments must contain a staging path instead of these PEM values.
type InstallCustomCertReq struct {
	SiteID         int64              `json:"site_id,omitempty"`
	Username       string             `json:"username"`
	Domain         string             `json:"domain"`
	PHPVersion     string             `json:"php_version"`
	SharedAccount  bool               `json:"shared_account,omitempty"`
	Limits         SiteResourceLimits `json:"limits"`
	CertificatePEM string             `json:"certificate_pem"`
	PrivateKeyPEM  string             `json:"private_key_pem"`
	ChainPEM       string             `json:"chain_pem,omitempty"`
}

type InstallCustomCertResult struct {
	Domain    string     `json:"domain"`
	Issuer    CertIssuer `json:"issuer"`
	CertPath  string     `json:"cert_path"`
	KeyPath   string     `json:"key_path"`
	ExpiresAt time.Time  `json:"expires_at"`
}

type CreateBackupReq struct {
	MaxArchiveBytes int64           `json:"max_archive_bytes,omitempty"`
	HostingPG       []hostpg.Target `json:"hosting_postgresql,omitempty"`
	SiteID          int64           `json:"site_id,omitempty"`
	SubscriptionID  int64           `json:"subscription_id"`
	Domain          string          `json:"domain"`
	Username        string          `json:"username"`
	Docroot         string          `json:"docroot"`
	Databases       []string        `json:"databases"`
	OutputDir       string          `json:"output_dir"`
}

type Customer struct {
	ID          int64     `json:"id"`
	LoginUserID int64     `json:"login_user_id,omitempty"`
	Email       string    `json:"email"`
	DisplayName string    `json:"display_name"`
	Company     string    `json:"company"`
	Status      string    `json:"status"`
	Notes       string    `json:"notes"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
	ResellerID  int64     `json:"reseller_id,omitempty"`
}

type CreateCustomerReq struct {
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Company     string `json:"company"`
	Notes       string `json:"notes"`
	EnableLogin bool   `json:"enable_login"`
	Password    string `json:"password,omitempty"`
	ResellerID  int64  `json:"reseller_id,omitempty"`
}

type CreateSubscriptionReq struct {
	ID               int64                    `json:"id,omitempty"`
	CustomerID       int64                    `json:"customer_id"`
	NewCustomer      *CreateCustomerReq       `json:"new_customer,omitempty"`
	PlanID           int64                    `json:"plan_id"`
	SubscriptionName string                   `json:"subscription_name"`
	SystemUsername   string                   `json:"system_username,omitempty"`
	Status           string                   `json:"status"`
	SyncMode         string                   `json:"sync_mode,omitempty"`
	Entitlements     SubscriptionEntitlements `json:"entitlements,omitempty"`
}

type ProviderScope struct {
	ActorUserID int64  `json:"actor_user_id"`
	Role        string `json:"role"`
	ResellerID  int64  `json:"reseller_id,omitempty"`
}

type Reseller struct {
	NotificationHost string    `json:"notification_host,omitempty"`
	NotificationFrom string    `json:"notification_from,omitempty"`
	PanelBrand       string    `json:"panel_brand,omitempty"`
	PanelTheme       string    `json:"panel_theme,omitempty"`
	ID               int64     `json:"id"`
	LoginUserID      int64     `json:"login_user_id"`
	Email            string    `json:"email"`
	DisplayName      string    `json:"display_name"`
	Company          string    `json:"company"`
	Status           string    `json:"status"`
	Notes            string    `json:"notes"`
	PlanName         string    `json:"plan_name,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

type ResellerPlan struct {
	ID               int64         `json:"id"`
	Name             string        `json:"name"`
	Description      string        `json:"description"`
	MaxCustomers     int           `json:"max_customers"`
	MaxSubscriptions int           `json:"max_subscriptions"`
	DiskMB           int           `json:"disk_mb"`
	MaxSites         int           `json:"max_sites"`
	MaxSubdomains    int           `json:"max_subdomains"`
	MaxDomainAliases int           `json:"max_domain_aliases"`
	MaxDatabases     int           `json:"max_databases"`
	BandwidthMB      int           `json:"bandwidth_mb"`
	MaxMailboxes     int           `json:"max_mailboxes"`
	MaxFTPAccounts   int           `json:"max_ftp_accounts"`
	MaxBackups       int           `json:"max_backups"`
	BackupStorageMB  int           `json:"backup_storage_mb"`
	AllowCustomPlans bool          `json:"allow_custom_plans"`
	AllowSSH         bool          `json:"allow_ssh"`
	AllowDNS         bool          `json:"allow_dns"`
	AllowTLS         bool          `json:"allow_tls"`
	AllowBackups     bool          `json:"allow_backups"`
	AllowPHPSettings bool          `json:"allow_php_settings"`
	HostingPolicy    HostingPolicy `json:"hosting_policy"`
	IsActive         bool          `json:"is_active"`
	CreatedAt        time.Time     `json:"created_at"`
	UpdatedAt        time.Time     `json:"updated_at"`
}

type ResellerSubscription struct {
	ID             int64     `json:"id"`
	ResellerID     int64     `json:"reseller_id"`
	ResellerPlanID int64     `json:"reseller_plan_id"`
	PlanName       string    `json:"plan_name"`
	Status         string    `json:"status"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type SubscriptionEntitlements struct {
	PreserveHostingPolicy bool               `json:"-"`
	StatisticsEdited      bool               `json:"-"`
	SubscriptionID        int64              `json:"subscription_id"`
	PlanName              string             `json:"plan_name"`
	DiskMB                int                `json:"disk_mb"`
	MaxSites              int                `json:"max_sites"`
	MaxDatabases          int                `json:"max_databases"`
	BandwidthMB           int                `json:"bandwidth_mb"`
	MaxMailboxes          int                `json:"max_mailboxes"`
	AllowSSH              bool               `json:"allow_ssh"`
	AllowDNS              bool               `json:"allow_dns"`
	BackupRetentionDays   int                `json:"backup_retention_days"`
	PHPAllowlist          string             `json:"php_allowlist"`
	PHPFPMMaxChildren     int                `json:"php_fpm_max_children"`
	PHPMemoryMB           int                `json:"php_memory_mb"`
	SiteDiskQuotaMB       int                `json:"site_disk_quota_mb"`
	MaxBackups            int                `json:"max_backups"`
	BackupStorageMB       int                `json:"backup_storage_mb"`
	SourceRevision        int                `json:"source_revision"`
	OverusePolicy         PlanOverusePolicy  `json:"overuse_policy"`
	DiskWarningPercent    int                `json:"disk_warning_percent"`
	TrafficWarningPercent int                `json:"traffic_warning_percent"`
	MaxSubdomains         int                `json:"max_subdomains"`
	MaxDomainAliases      int                `json:"max_domain_aliases"`
	MaxFTPAccounts        int                `json:"max_ftp_accounts"`
	ValidityDays          int                `json:"validity_days"`
	HostingEnabled        bool               `json:"hosting_enabled"`
	DefaultPHPVersion     string             `json:"default_php_version"`
	AllowTLS              bool               `json:"allow_tls"`
	AllowBackups          bool               `json:"allow_backups"`
	AllowPHPSettings      bool               `json:"allow_php_settings"`
	ServicePresets        PlanServicePresets `json:"service_presets"`
	HostingPolicy         HostingPolicy      `json:"hosting_policy"`
}

type PlanOverusePolicy string

const (
	PlanOveruseBlock            PlanOverusePolicy = "block"
	PlanOveruseNormal           PlanOverusePolicy = "normal"
	PlanOveruseNotify           PlanOverusePolicy = "notify"
	PlanOveruseNotSuspend       PlanOverusePolicy = "not_suspend"
	PlanOveruseNotSuspendNotify PlanOverusePolicy = "not_suspend_notify"
)

type PlanLifecycleStatus string

const (
	PlanLifecycleDraft   PlanLifecycleStatus = "draft"
	PlanLifecycleActive  PlanLifecycleStatus = "active"
	PlanLifecycleRetired PlanLifecycleStatus = "retired"
)

type SubscriptionComplianceStatus string

const (
	SubscriptionComplianceCompliant         SubscriptionComplianceStatus = "compliant"
	SubscriptionComplianceOverLimit         SubscriptionComplianceStatus = "over_limit"
	SubscriptionComplianceCapabilityBlocked SubscriptionComplianceStatus = "capability_blocked"
	SubscriptionComplianceUnknown           SubscriptionComplianceStatus = "unknown"
)

type PlanEnforcementKind string

const (
	PlanEnforcementHardLimit            PlanEnforcementKind = "hard_limit"
	PlanEnforcementMeasuredLimit        PlanEnforcementKind = "measured_limit"
	PlanEnforcementServicePermission    PlanEnforcementKind = "service_permission"
	PlanEnforcementManagementPermission PlanEnforcementKind = "management_permission"
	PlanEnforcementCreationDefault      PlanEnforcementKind = "creation_default"
	PlanEnforcementStoredOnly           PlanEnforcementKind = "stored_only"
)

type PlanContractField struct {
	Path        string              `json:"path"`
	Label       string              `json:"label"`
	Enforcement PlanEnforcementKind `json:"enforcement"`
	Description string              `json:"description,omitempty"`
}

type PlanRevision struct {
	ID              int64               `json:"id"`
	PlanID          int64               `json:"plan_id"`
	Revision        int                 `json:"revision"`
	LifecycleStatus PlanLifecycleStatus `json:"lifecycle_status"`
	Definition      json.RawMessage     `json:"definition"`
	DefinitionHash  string              `json:"definition_hash"`
	ActorUserID     int64               `json:"actor_user_id,omitempty"`
	ActorLabel      string              `json:"actor_label,omitempty"`
	ChangeReason    string              `json:"change_reason"`
	CreatedAt       time.Time           `json:"created_at"`
}

type PlanFieldChange struct {
	Path        string              `json:"path"`
	Label       string              `json:"label"`
	OldValue    string              `json:"old_value"`
	NewValue    string              `json:"new_value"`
	Enforcement PlanEnforcementKind `json:"enforcement"`
}

type SubscriptionImpact struct {
	SubscriptionID   int64    `json:"subscription_id"`
	SubscriptionName string   `json:"subscription_name"`
	CustomerName     string   `json:"customer_name"`
	Violations       []string `json:"violations"`
}

type PlanCapabilityIssue struct {
	Code     string `json:"code"`
	Field    string `json:"field"`
	Message  string `json:"message"`
	Blocking bool   `json:"blocking"`
}

type PlanDefinition struct {
	ID              int64               `json:"id,omitempty"`
	ResellerID      int64               `json:"reseller_id,omitempty"`
	Name            string              `json:"name"`
	Description     string              `json:"description"`
	PriceCents      *int64              `json:"price_cents,omitempty"`
	Resources       PlanResources       `json:"resources"`
	Permissions     PlanPermissions     `json:"permissions"`
	Presets         PlanServicePresets  `json:"presets"`
	HostingPolicy   HostingPolicy       `json:"hosting_policy"`
	LifecycleStatus PlanLifecycleStatus `json:"lifecycle_status"`
	IsActive        bool                `json:"is_active"`
	Revision        int                 `json:"revision"`
}

type PlanPreview struct {
	SyncedSubscriptions int                   `json:"synced_subscriptions"`
	LockedSubscriptions int                   `json:"locked_subscriptions"`
	CustomSubscriptions int                   `json:"custom_subscriptions"`
	CommittedDiskMB     int                   `json:"committed_disk_mb"`
	ServerCapacityMB    int                   `json:"server_capacity_mb"`
	ResellerCommittedMB int                   `json:"reseller_committed_disk_mb"`
	ResellerCapacityMB  int                   `json:"reseller_capacity_mb"`
	HasResellerCapacity bool                  `json:"has_reseller_capacity"`
	Changes             []PlanFieldChange     `json:"changes,omitempty"`
	SubscriptionImpacts []SubscriptionImpact  `json:"subscription_impacts,omitempty"`
	CapabilityIssues    []PlanCapabilityIssue `json:"capability_issues,omitempty"`
	BlockingReasons     []string              `json:"blocking_reasons,omitempty"`
	Warnings            []string              `json:"warnings,omitempty"`
	Allowed             bool                  `json:"allowed"`
	Warning             string                `json:"warning,omitempty"`
}

type PlanResources struct {
	DiskMB                int               `json:"disk_mb"`
	TrafficMB             int               `json:"traffic_mb"`
	MaxSites              int               `json:"max_sites"`
	MaxDatabases          int               `json:"max_databases"`
	MaxMailboxes          int               `json:"max_mailboxes"`
	MaxBackups            int               `json:"max_backups"`
	BackupStorageMB       int               `json:"backup_storage_mb"`
	MaxSubdomains         int               `json:"max_subdomains"`
	MaxDomainAliases      int               `json:"max_domain_aliases"`
	MaxFTPAccounts        int               `json:"max_ftp_accounts"`
	ValidityDays          int               `json:"validity_days"`
	OverusePolicy         PlanOverusePolicy `json:"overuse_policy"`
	DiskWarningPercent    int               `json:"disk_warning_percent"`
	TrafficWarningPercent int               `json:"traffic_warning_percent"`
	BackupRetentionDays   int               `json:"backup_retention_days"`
	SiteDiskQuotaMB       int               `json:"site_disk_quota_mb"`
	PHPFPMMaxChildren     int               `json:"php_fpm_max_children"`
	PHPMemoryMB           int               `json:"php_memory_mb"`
	PHPAllowlist          string            `json:"php_allowlist"`
}

type PlanPermissions struct {
	HostingEnabled   bool `json:"hosting_enabled"`
	AllowSSH         bool `json:"allow_ssh"`
	AllowDNS         bool `json:"allow_dns"`
	AllowTLS         bool `json:"allow_tls"`
	AllowBackups     bool `json:"allow_backups"`
	AllowPHPSettings bool `json:"allow_php_settings"`
}

type PlanServicePresets struct {
	SchemaVersion int               `json:"schema_version"`
	Hosting       HostingPreset     `json:"hosting"`
	PHP           PHPPreset         `json:"php"`
	Mail          MailPreset        `json:"mail"`
	DNS           DNSPreset         `json:"dns"`
	Performance   PerformancePreset `json:"performance"`
	Logs          LogsPreset        `json:"logs"`
}

type HostingPreset struct {
	WebServer          string   `json:"web_server"`
	PreferredDomain    string   `json:"preferred_domain"`
	DefaultPHPVersion  string   `json:"default_php_version"`
	AllowedPHPVersions []string `json:"allowed_php_versions"`
}

type PHPPreset struct {
	MaxExecutionSeconds int  `json:"max_execution_seconds"`
	MaxInputSeconds     int  `json:"max_input_seconds"`
	PostMaxMB           int  `json:"post_max_mb"`
	UploadMaxMB         int  `json:"upload_max_mb"`
	FPMMaxRequests      int  `json:"fpm_max_requests"`
	DisplayErrors       bool `json:"display_errors"`
	LogErrors           bool `json:"log_errors"`
	AllowURLFOpen       bool `json:"allow_url_fopen"`
}

type MailPreset struct {
	WebmailEnabled bool   `json:"webmail_enabled"`
	SpamFilter     bool   `json:"spam_filter"`
	DKIM           bool   `json:"dkim"`
	DMARCPolicy    string `json:"dmarc_policy"`
}

type DNSPreset struct {
	Mode       string `json:"mode"`
	DefaultTTL int    `json:"default_ttl"`
}

type PerformancePreset struct {
	MaxConnections  int  `json:"max_connections"`
	StaticFileCache bool `json:"static_file_cache"`
}

type LogsPreset struct {
	StatisticsEngine  string `json:"statistics_engine"`
	RotationEnabled   bool   `json:"rotation_enabled"`
	RetentionDays     int    `json:"retention_days"`
	StatisticsEnabled bool   `json:"statistics_enabled"`
}

type SubscriptionUsage struct {
	SubscriptionID int64     `json:"subscription_id"`
	PeriodStart    time.Time `json:"period_start"`
	SiteBytes      int64     `json:"site_bytes"`
	DatabaseBytes  int64     `json:"database_bytes"`
	BackupBytes    int64     `json:"backup_bytes"`
	DiskBytes      int64     `json:"disk_bytes"`
	TrafficBytes   int64     `json:"traffic_bytes"`
	Complete       bool      `json:"complete"`
	CollectedAt    time.Time `json:"collected_at"`
	LastError      string    `json:"last_error,omitempty"`
}

type UsageAlert struct {
	ID             int64  `json:"id"`
	SubscriptionID int64  `json:"subscription_id"`
	Kind           string `json:"kind"`
	Severity       string `json:"severity"`
	Title          string `json:"title"`
	Body           string `json:"body"`
	// ReadAt is the current viewer's receipt, never shared notification state.
	ReadAt     time.Time `json:"read_at,omitempty"`
	ResolvedAt time.Time `json:"resolved_at,omitempty"`
	CreatedAt  time.Time `json:"created_at"`
}

type UsageCursor struct {
	DeviceID int64 `json:"device_id"`
	Inode    int64 `json:"inode"`
	Offset   int64 `json:"offset"`
}

type SiteUsageInput struct {
	SiteID    int64       `json:"site_id"`
	Username  string      `json:"username"`
	Domain    string      `json:"domain"`
	AccessLog string      `json:"access_log"`
	Cursor    UsageCursor `json:"cursor"`
}

type CollectUsageReq struct {
	HostingPG        []hostpg.Target  `json:"hosting_postgresql,omitempty"`
	SubscriptionID   int64            `json:"subscription_id,omitempty"`
	Sites            []SiteUsageInput `json:"sites"`
	AccountUsernames []string         `json:"account_usernames"`
	Databases        []string         `json:"databases"`
	PeriodStart      time.Time        `json:"period_start"`
}

type SiteUsageResult struct {
	SiteID       int64       `json:"site_id"`
	HomeBytes    int64       `json:"home_bytes"`
	TrafficBytes int64       `json:"traffic_bytes"`
	RequestCount int64       `json:"request_count"`
	ErrorCount   int64       `json:"error_count"`
	Cursor       UsageCursor `json:"cursor"`
}

type CollectUsageResult struct {
	Sites         []SiteUsageResult `json:"sites"`
	AccountBytes  int64             `json:"account_bytes"`
	DatabaseBytes int64             `json:"database_bytes"`
}

type RuntimeCapabilities struct {
	NodeAvailable       bool                   `json:"node_available"`
	PythonAvailable     bool                   `json:"python_available"`
	ACMEAvailable       bool                   `json:"acme_available"`
	GoAccessAvailable   bool                   `json:"goaccess_available"`
	GoAccessVersion     string                 `json:"goaccess_version,omitempty"`
	PHPVersions         []string               `json:"php_versions"`
	PHPRuntimes         []PHPRuntimeCapability `json:"php_runtimes,omitempty"`
	ComposerAvailable   bool                   `json:"composer_available"`
	ComposerVersion     string                 `json:"composer_version,omitempty"`
	WPCLIAvailable      bool                   `json:"wp_cli_available"`
	WPCLIVersion        string                 `json:"wp_cli_version,omitempty"`
	DiskQuota           bool                   `json:"disk_quota"`
	WAFAvailable        bool                   `json:"waf_available"`
	PostgreSQLAvailable bool                   `json:"postgresql_available"`
	ValkeyAvailable     bool                   `json:"valkey_available"`
}

type AddonPlan struct {
	ID           int64                    `json:"id"`
	ResellerID   int64                    `json:"reseller_id,omitempty"`
	Name         string                   `json:"name"`
	Description  string                   `json:"description"`
	Entitlements SubscriptionEntitlements `json:"entitlements"`
	IsActive     bool                     `json:"is_active"`
	Revision     int                      `json:"revision"`
}

type SetHostingStateReq struct {
	SiteID     int64  `json:"site_id,omitempty"`
	Username   string `json:"username"`
	Domain     string `json:"domain"`
	PHPVersion string `json:"php_version"`
	State      string `json:"state"`
}

type ApplySiteRuntimeReq struct {
	SiteID            int64               `json:"site_id,omitempty"`
	Username          string              `json:"username"`
	Domain            string              `json:"domain"`
	CurrentPHPVersion string              `json:"current_php_version"`
	DesiredPHPVersion string              `json:"desired_php_version"`
	State             string              `json:"state"`
	SharedAccount     bool                `json:"shared_account,omitempty"`
	HTTPSRedirect     bool                `json:"https_redirect"`
	TLSCertPath       string              `json:"tls_cert_path,omitempty"`
	TLSKeyPath        string              `json:"tls_key_path,omitempty"`
	Limits            SiteResourceLimits  `json:"limits"`
	HostingMode       HostingMode         `json:"hosting_mode,omitempty"`
	Application       *PHPApplicationSpec `json:"php_application,omitempty"`
}

type UpdateSiteSettingsReq struct {
	PreserveStatus        bool   `json:"-"`
	PreserveHTTPSRedirect bool   `json:"-"`
	SiteID                int64  `json:"site_id"`
	Section               string `json:"-"`
	DesiredStatus         string `json:"desired_status"`
	DesiredPHPVersion     string `json:"desired_php_version"`
	DesiredHTTPSRedirect  bool   `json:"desired_https_redirect"`
}

type UpdateSitePHPSettingsReq struct {
	SiteID            int64           `json:"site_id"`
	ActorUserID       int64           `json:"-"`
	DesiredPHPVersion string          `json:"desired_php_version"`
	PolicyPatch       json.RawMessage `json:"policy_patch"`
}

type DNSRecord struct {
	ID                int64  `json:"id,omitempty"`
	ZoneID            int64  `json:"zone_id,omitempty"`
	OwnerSiteID       int64  `json:"owner_site_id,omitempty"`
	Host              string `json:"host"`
	Type              string `json:"type"`
	Value             string `json:"value"`
	Priority          int    `json:"priority,omitempty"`
	Weight            int    `json:"weight,omitempty"`
	Port              int    `json:"port,omitempty"`
	TTL               int    `json:"ttl"`
	Origin            string `json:"origin,omitempty"`
	TemplateRecordKey string `json:"template_record_key,omitempty"`
	TemplateRevision  int64  `json:"template_revision,omitempty"`
	LocallyModified   bool   `json:"locally_modified,omitempty"`
}

type OnboardSubscriptionReq struct {
	CustomerMode     string            `json:"customer_mode"`
	CustomerID       int64             `json:"customer_id,omitempty"`
	Customer         CreateCustomerReq `json:"customer"`
	PlanID           int64             `json:"plan_id"`
	SubscriptionName string            `json:"subscription_name"`
	CreateSite       bool              `json:"create_site"`
	Site             CreateSiteReq     `json:"site"`
}

type SearchResult struct {
	Tools  []string `json:"tools,omitempty"`
	Kind   string   `json:"kind"`
	ID     int64    `json:"id"`
	Label  string   `json:"label"`
	Detail string   `json:"detail"`
	URL    string   `json:"url"`
}

type MailWorkspaceSummary struct {
	Domains         int `json:"domains"`
	ActiveDomains   int `json:"active_domains"`
	Mailboxes       int `json:"mailboxes"`
	Aliases         int `json:"aliases"`
	FailedResources int `json:"failed_resources"`
}

// MailSettingsView is safe to render or return as JSON. Relay credentials are
// represented only by a boolean and never leave the control plane.
type MailSettingsView struct {
	MailHostname        string `json:"mail_hostname"`
	SmarthostHost       string `json:"smarthost_host"`
	SmarthostPort       int    `json:"smarthost_port"`
	SmarthostUsername   string `json:"smarthost_username"`
	SmarthostConfigured bool   `json:"smarthost_configured"`
	OutboundRateLimit   string `json:"outbound_rate_limit"`
	QueueAlertThreshold int    `json:"queue_alert_threshold"`
}

type MailSettingsUpdate struct {
	MailHostname        string `json:"mail_hostname"`
	SmarthostHost       string `json:"smarthost_host"`
	SmarthostPort       int    `json:"smarthost_port"`
	SmarthostUsername   string `json:"smarthost_username"`
	SmarthostPassword   string `json:"-"`
	ClearSmarthost      bool   `json:"clear_smarthost"`
	OutboundRateLimit   string `json:"outbound_rate_limit"`
	QueueAlertThreshold int    `json:"queue_alert_threshold"`
}

type MailServerStatus struct {
	State       string    `json:"state"`
	Version     string    `json:"version"`
	Listeners   []int     `json:"listeners"`
	TotalQueued int       `json:"total_queued"`
	LastError   string    `json:"last_error,omitempty"`
	CheckedAt   time.Time `json:"checked_at"`
}

type AuditEvent struct {
	ID             int64           `json:"id"`
	ActorUserID    int64           `json:"actor_user_id"`
	ActorEmail     string          `json:"actor_email"`
	CustomerID     int64           `json:"customer_id,omitempty"`
	SubscriptionID int64           `json:"subscription_id,omitempty"`
	Action         string          `json:"action"`
	TargetType     string          `json:"target_type"`
	TargetID       int64           `json:"target_id,omitempty"`
	Metadata       json.RawMessage `json:"metadata,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}

type SubscriptionSummary struct {
	SetupPolicy      *HostingPolicy `json:"-"`
	ID               int64          `json:"id"`
	PrimarySiteID    int64          `json:"primary_site_id,omitempty"`
	CustomerID       int64          `json:"customer_id"`
	CustomerUserID   int64          `json:"customer_user_id,omitempty"`
	CustomerEmail    string         `json:"customer_email"`
	CustomerName     string         `json:"customer_name"`
	CustomerCompany  string         `json:"customer_company"`
	PlanID           int64          `json:"plan_id"`
	PlanName         string         `json:"plan_name"`
	SubscriptionName string         `json:"subscription_name"`
	// Deleting is true from the moment deletion is confirmed until it is done.
	Deleting              bool                         `json:"deleting,omitempty"`
	Status                string                       `json:"status"`
	MaxSites              int                          `json:"max_sites"`
	MaxDatabases          int                          `json:"max_databases"`
	DiskMB                int                          `json:"disk_mb"`
	MaxBackups            int                          `json:"max_backups"`
	BackupStorageMB       int                          `json:"backup_storage_mb"`
	SitesUsed             int                          `json:"sites_used"`
	DomainsUsed           int                          `json:"domains_used"`
	SubdomainsUsed        int                          `json:"subdomains_used"`
	DatabasesUsed         int                          `json:"databases_used"`
	BackupsUsed           int                          `json:"backups_used"`
	BackupBytesUsed       int64                        `json:"backup_bytes_used"`
	Warning               string                       `json:"warning,omitempty"`
	CreatedAt             time.Time                    `json:"created_at"`
	UpdatedAt             time.Time                    `json:"updated_at"`
	ResellerID            int64                        `json:"reseller_id,omitempty"`
	SyncMode              string                       `json:"sync_mode"`
	SyncStatus            string                       `json:"sync_status"`
	PlanRevision          int                          `json:"plan_revision"`
	SyncError             string                       `json:"sync_error,omitempty"`
	ComplianceStatus      SubscriptionComplianceStatus `json:"compliance_status"`
	ComplianceError       string                       `json:"compliance_error,omitempty"`
	ComplianceCheckedAt   time.Time                    `json:"compliance_checked_at,omitempty"`
	AllowDNS              bool                         `json:"allow_dns"`
	AllowSSH              bool                         `json:"allow_ssh"`
	PHPAllowlist          string                       `json:"php_allowlist"`
	PHPFPMMaxChildren     int                          `json:"php_fpm_max_children"`
	PHPMemoryMB           int                          `json:"php_memory_mb"`
	SiteDiskQuotaMB       int                          `json:"site_disk_quota_mb"`
	BandwidthMB           int                          `json:"bandwidth_mb"`
	MaxMailboxes          int                          `json:"max_mailboxes"`
	BackupRetentionDays   int                          `json:"backup_retention_days"`
	MaxSubdomains         int                          `json:"max_subdomains"`
	MaxDomainAliases      int                          `json:"max_domain_aliases"`
	MaxFTPAccounts        int                          `json:"max_ftp_accounts"`
	ValidityDays          int                          `json:"validity_days"`
	HostingEnabled        bool                         `json:"hosting_enabled"`
	DefaultPHPVersion     string                       `json:"default_php_version"`
	AllowTLS              bool                         `json:"allow_tls"`
	AllowBackups          bool                         `json:"allow_backups"`
	AllowPHPSettings      bool                         `json:"allow_php_settings"`
	OverusePolicy         PlanOverusePolicy            `json:"overuse_policy"`
	DiskWarningPercent    int                          `json:"disk_warning_percent"`
	TrafficWarningPercent int                          `json:"traffic_warning_percent"`
	ServicePresets        PlanServicePresets           `json:"service_presets"`
	AddonIDs              []int64                      `json:"addon_ids,omitempty"`
}

type CreateBackupResult struct {
	ArchivePath string `json:"archive_path"`
	SizeBytes   int64  `json:"size_bytes"`
	SHA256      string `json:"sha256"`
}

type DeleteBackupReq struct {
	ArchivePath string `json:"archive_path"`
}

type DeleteBackupResult struct {
	ArchivePath string `json:"archive_path"`
	Deleted     bool   `json:"deleted"`
}

// RestoreRequest is what a person asks for when restoring a website backup.
type RestoreRequest struct {
	BackupID int64
	// TargetSiteID names the website to overwrite. Zero means the backup's own.
	TargetSiteID int64
	// BackUpFirst saves the website as it is now, and restores only once that
	// copy is safe.
	BackUpFirst bool
}

type RestoreBackupReq struct {
	HostingPG      []hostpg.Target `json:"hosting_postgresql,omitempty"`
	SHA256         string          `json:"sha256,omitempty"`
	SiteID         int64           `json:"site_id,omitempty"`
	SubscriptionID int64           `json:"subscription_id,omitempty"`
	Domain         string          `json:"domain"`
	Username       string          `json:"username"`
	Docroot        string          `json:"docroot"`
	ArchivePath    string          `json:"archive_path"`
	Databases      []string        `json:"databases"`
}

type RestoreBackupResult struct {
	Domain            string   `json:"domain"`
	RestoredFiles     int      `json:"restored_files"`
	RestoredDatabases []string `json:"restored_databases"`
	PreviousDocroot   string   `json:"previous_docroot"`
}

type ConfigureWebmailReq struct {
	SiteID         int64  `json:"site_id,omitempty"`
	SubscriptionID int64  `json:"subscription_id,omitempty"`
	Domain         string `json:"domain"`
	Hostname       string `json:"hostname"`
	RoundcubeRoot  string `json:"roundcube_root"`
}

type ConfigureWebmailResult struct {
	Hostname    string `json:"hostname"`
	ConfigPath  string `json:"config_path"`
	EnabledPath string `json:"enabled_path"`
}

type ConfigureDNSZoneReq struct {
	DNSSEC            bool           `json:"dnssec,omitempty"`
	SiteID            int64          `json:"site_id,omitempty"`
	SubscriptionID    int64          `json:"subscription_id,omitempty"`
	ZoneID            int64          `json:"zone_id,omitempty"`
	DesiredRevision   int64          `json:"desired_revision,omitempty"`
	Domain            string         `json:"domain"`
	Address           string         `json:"address"`
	IPv6Address       string         `json:"ipv6_address,omitempty"`
	Serial            int64          `json:"serial"`
	ZoneDir           string         `json:"zone_dir"`
	Mode              string         `json:"mode,omitempty"`
	UpstreamPrimaries []string       `json:"upstream_primaries,omitempty"`
	TransferCIDRs     []string       `json:"transfer_cidrs,omitempty"`
	SOA               DNSSOASettings `json:"soa"`
	Records           []DNSRecord    `json:"records,omitempty"`
}

type ConfigureDNSZoneResult struct {
	Domain          string `json:"domain"`
	ZonePath        string `json:"zone_path"`
	IncludePath     string `json:"include_path"`
	Serial          int64  `json:"serial"`
	DesiredRevision int64  `json:"desired_revision,omitempty"`
	Mode            string `json:"mode,omitempty"`
}

type ReconcileSiteReq struct {
	ActiveDeploymentID int64                `json:"active_deployment_id,omitempty"`
	SiteID             int64                `json:"site_id,omitempty"`
	CustomerID         int64                `json:"customer_id,omitempty"`
	SubscriptionID     int64                `json:"subscription_id,omitempty"`
	Username           string               `json:"username"`
	Domain             string               `json:"domain"`
	SharedAccount      bool                 `json:"shared_account,omitempty"`
	PHPVersion         string               `json:"php_version"`
	DesiredPHPVersion  string               `json:"desired_php_version,omitempty"`
	EnableWebmail      bool                 `json:"enable_webmail"`
	EnableDNS          bool                 `json:"enable_dns"`
	DNSZoneID          int64                `json:"dns_zone_id,omitempty"`
	DNSSerial          int64                `json:"dns_serial,omitempty"`
	Address            string               `json:"address"`
	State              string               `json:"state,omitempty"`
	HTTPSRedirect      bool                 `json:"https_redirect,omitempty"`
	TLSCertPath        string               `json:"tls_cert_path,omitempty"`
	TLSKeyPath         string               `json:"tls_key_path,omitempty"`
	Limits             SiteResourceLimits   `json:"limits,omitempty"`
	DNSRecords         []DNSRecord          `json:"dns_records,omitempty"`
	DNSZone            *ConfigureDNSZoneReq `json:"dns_zone,omitempty"`
	HostingMode        HostingMode          `json:"hosting_mode,omitempty"`
	Application        *PHPApplicationSpec  `json:"php_application,omitempty"`
}

type ReconcileDatabaseReq struct {
	Engine         DBEngine `json:"engine,omitempty"`
	Principal      string   `json:"principal,omitempty"`
	DatabaseID     int64    `json:"database_id"`
	CustomerID     int64    `json:"customer_id,omitempty"`
	SubscriptionID int64    `json:"subscription_id,omitempty"`
	Name           string   `json:"name"`
}

type ReconcileSystemReq struct {
	Sites     []ReconcileSiteReq     `json:"sites"`
	Databases []ReconcileDatabaseReq `json:"databases,omitempty"`
}

type ReconcileResourceResult struct {
	ResourceType   string `json:"resource_type"`
	ResourceID     int64  `json:"resource_id,omitempty"`
	CustomerID     int64  `json:"customer_id,omitempty"`
	SubscriptionID int64  `json:"subscription_id,omitempty"`
	Name           string `json:"name"`
	Outcome        string `json:"outcome"`
	Error          string `json:"error,omitempty"`
}

type ReconcileSystemResult struct {
	SitesTotal int                       `json:"sites_total"`
	SitesOK    int                       `json:"sites_ok"`
	Failed     int                       `json:"failed"`
	Attention  int                       `json:"attention"`
	Resources  []ReconcileResourceResult `json:"resources,omitempty"`
}

type AdminerSSO struct {
	Token         string `json:"token"`
	ExpiresAtUnix int64  `json:"expires_at_unix"`
}
