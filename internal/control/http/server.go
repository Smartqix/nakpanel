package panelhttp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net/http"
	"net/mail"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/a-h/templ"
	"github.com/nakroteck/nakpanel/internal/certificates"
	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/display"
	controlfiles "github.com/nakroteck/nakpanel/internal/control/filemanager"
	controlphpapp "github.com/nakroteck/nakpanel/internal/control/phpapp"
	controlpolicy "github.com/nakroteck/nakpanel/internal/control/policy"
	"github.com/nakroteck/nakpanel/internal/control/provision"
	controlquota "github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/control/readiness"
	"github.com/nakroteck/nakpanel/internal/control/serveradmin"
	"github.com/nakroteck/nakpanel/internal/control/servertiming"
	"github.com/nakroteck/nakpanel/internal/control/sitehook"
	"github.com/nakroteck/nakpanel/internal/control/web"
	"github.com/nakroteck/nakpanel/internal/control/webstatistics"
	controlwordpress "github.com/nakroteck/nakpanel/internal/control/wordpress"
	"github.com/nakroteck/nakpanel/internal/site"
	"github.com/nakroteck/nakpanel/internal/types"
	"github.com/nakroteck/nakpanel/internal/version"
)

const (
	SessionCookieName = "nakpanel_session"
	maxFormBodyBytes  = 1 << 20
)

type UserStore interface {
	FindUserByEmail(ctx context.Context, email string) (auth.User, error)
}

type SiteCreator interface {
	WebsitePolicy(context.Context, auth.SessionUser, int64, int64, bool) (types.HostingPolicy, types.RuntimeCapabilities, error)
	CreateSiteFor(ctx context.Context, owner auth.SessionUser, resourceOwnerID int64, req types.CreateSiteReq) (int64, error)
}

type SubdomainCreator interface {
	CreateSubdomainFor(ctx context.Context, owner auth.SessionUser, parentSiteID int64, label, phpVersion string) (int64, error)
}

type DatabaseCreator interface {
	CreateDatabaseFor(ctx context.Context, owner auth.SessionUser, resourceOwnerID int64, req types.CreateDatabaseReq) (int64, error)
}

type CertificateIssuer interface {
	IssueCertificate(ctx context.Context, owner auth.SessionUser, domain string, issuer types.CertIssuer) (int64, error)
}

type CustomCertificateInstaller interface {
	InstallCustomCertificate(context.Context, auth.SessionUser, int64, certificates.Bundle) (int64, error)
}

type DashboardReader interface {
	GetDashboard(ctx context.Context, owner auth.SessionUser) (dashboard.Data, error)
}

type RouteDashboardReader interface {
	GetDashboardSections(ctx context.Context, owner auth.SessionUser, sections dashboard.LoadSection) (dashboard.Data, error)
}

type PHPApplicationService interface {
	Workspace(context.Context, auth.SessionUser, int64) (controlphpapp.Workspace, error)
	RuntimeCapabilities(context.Context) (types.RuntimeCapabilities, error)
	ConfigureApplication(context.Context, auth.SessionUser, int64, controlphpapp.ConfigureApplicationInput) (types.PHPApplicationSpec, error)
	QueueDeployment(context.Context, auth.SessionUser, int64, controlphpapp.DeploymentInput) (types.PHPDeployment, error)
	QueueRollback(context.Context, auth.SessionUser, int64, int64) (types.PHPDeployment, error)
	UpsertEnvironment(context.Context, auth.SessionUser, int64, controlphpapp.EnvironmentInput) (types.PHPEnvironmentVariable, error)
	DeleteEnvironment(context.Context, auth.SessionUser, int64, string) error
	UpsertWorker(context.Context, auth.SessionUser, int64, controlphpapp.WorkerInput) (types.PHPWorker, error)
	DeleteWorker(context.Context, auth.SessionUser, int64, int64) error
	SetWorkerState(context.Context, auth.SessionUser, int64, int64, string) error
	RequestReconcile(context.Context, auth.SessionUser, int64) error
}

type WordPressService interface {
	SetUpdatePolicy(context.Context, auth.SessionUser, int64, string) error
	PreflightNewSite(context.Context, auth.SessionUser, int64) error
	Workspace(context.Context, auth.SessionUser, int64) (controlwordpress.Workspace, error)
	Install(context.Context, auth.SessionUser, int64, controlwordpress.InstallInput) (controlwordpress.Instance, controlwordpress.Operation, error)
	QueueOperation(context.Context, auth.SessionUser, int64, controlwordpress.OperationInput) (controlwordpress.Operation, error)
	Detach(context.Context, auth.SessionUser, int64) error
	Uninstall(context.Context, auth.SessionUser, int64, controlwordpress.UninstallInput) (controlwordpress.Operation, error)
}
type MailImportService interface {
	Workspace(context.Context, auth.SessionUser, int64, string) (types.MailImportWorkspace, error)
	Preview(context.Context, auth.SessionUser, types.MailImportRequest) (types.MailImportPreview, error)
	Start(context.Context, auth.SessionUser, string) (types.MailImport, error)
	Status(context.Context, auth.SessionUser, string) (types.MailImport, error)
	Transition(context.Context, auth.SessionUser, string, string) (types.MailImport, error)
	Stage(context.Context, auth.SessionUser, int64, io.Reader) (types.StageMaildirResult, error)
	MapFolders(context.Context, auth.SessionUser, string, []types.MailImportMapping) error
}

type Phase6Manager interface {
	CreateBackupFor(ctx context.Context, owner auth.SessionUser, resourceOwnerID int64, req types.CreateBackupReq) (int64, error)
	RestoreBackup(ctx context.Context, owner auth.SessionUser, req types.RestoreRequest) (int64, error)
	ConfigureWebmail(ctx context.Context, owner auth.SessionUser, domain string) (int64, error)
	ConfigureDNS(ctx context.Context, owner auth.SessionUser, domain string, address string) (int64, error)
	ReconcileSystem(ctx context.Context, owner auth.SessionUser) (int64, error)
	CreateAdminerToken(ctx context.Context, owner auth.SessionUser) (types.AdminerSSO, error)
}

type QuotaManager interface {
	UpsertAccountQuota(ctx context.Context, owner auth.SessionUser, limits controlquota.Limits) error
	UpsertPlan(ctx context.Context, owner auth.SessionUser, plan controlquota.Plan) (controlquota.Plan, error)
	SetPlanActive(ctx context.Context, owner auth.SessionUser, planID int64, active bool) error
	DeletePlan(ctx context.Context, owner auth.SessionUser, planID int64) error
	SetPlanStatuses(ctx context.Context, owner auth.SessionUser, planIDs []int64, active bool) error
	AssignSubscription(ctx context.Context, owner auth.SessionUser, customerUserID int64, planID int64) (controlquota.SubscriptionAssignment, error)
	CreateCustomer(ctx context.Context, owner auth.SessionUser, req types.CreateCustomerReq) (types.Customer, error)
	EnableCustomerLogin(ctx context.Context, owner auth.SessionUser, customerID int64, email string, password string) (types.Customer, error)
	SetCustomerStatus(ctx context.Context, owner auth.SessionUser, customerID int64, status string) error
	SetCustomerStatuses(ctx context.Context, owner auth.SessionUser, customerIDs []int64, status string) error
	SetSubscriptionStatus(ctx context.Context, owner auth.SessionUser, subscriptionID int64, status string) error
	SetSubscriptionStatuses(ctx context.Context, owner auth.SessionUser, subscriptionIDs []int64, status string) error
	CreateSubscription(ctx context.Context, owner auth.SessionUser, req types.CreateSubscriptionReq) (types.SubscriptionSummary, error)
	UpdateSettings(ctx context.Context, owner auth.SessionUser, settings controlquota.Settings) error
	UpdateCurrency(ctx context.Context, owner auth.SessionUser, code string) error
	CreateReseller(ctx context.Context, owner auth.SessionUser, req types.CreateCustomerReq, planID int64) (types.Reseller, error)
	SetResellerStatus(ctx context.Context, owner auth.SessionUser, resellerID int64, status string) error
	SetResellerStatuses(ctx context.Context, owner auth.SessionUser, resellerIDs []int64, status string) error
	UpsertResellerPlan(ctx context.Context, owner auth.SessionUser, plan types.ResellerPlan) (types.ResellerPlan, error)
	SetResellerPlanStatuses(ctx context.Context, owner auth.SessionUser, planIDs []int64, active bool) error
	TransferCustomer(ctx context.Context, owner auth.SessionUser, customerID, resellerID int64) error
	UpsertAddonPlan(ctx context.Context, owner auth.SessionUser, addon types.AddonPlan) (types.AddonPlan, error)
	SetAddonPlanStatuses(ctx context.Context, owner auth.SessionUser, addonIDs []int64, active bool) error
	SetSubscriptionAddons(ctx context.Context, owner auth.SessionUser, subscriptionID int64, addonIDs []int64) error
	SyncSubscription(ctx context.Context, owner auth.SessionUser, subscriptionID int64) error
	SetSubscriptionMode(ctx context.Context, owner auth.SessionUser, subscriptionID int64, mode string, custom types.SubscriptionEntitlements) error
}

type DomainManager interface {
	UpdateSiteSettings(ctx context.Context, owner auth.SessionUser, req types.UpdateSiteSettingsReq) error
	UpdateSitePHPSettings(ctx context.Context, owner auth.SessionUser, req types.UpdateSitePHPSettingsReq) error
	SetTLSAutoRenew(ctx context.Context, owner auth.SessionUser, siteID int64, enabled bool) error
	UpsertDNSRecord(ctx context.Context, owner auth.SessionUser, siteID int64, record types.DNSRecord) error
	DeleteDNSRecord(ctx context.Context, owner auth.SessionUser, siteID, recordID int64) error
	ChangeSubscriptionPlans(ctx context.Context, owner auth.SessionUser, subscriptionIDs []int64, planID int64) error
	ChangeSubscriptionSubscriber(ctx context.Context, owner auth.SessionUser, subscriptionIDs []int64, customerID int64) error
}

type DNSTemplateManager interface {
	SitePreview(context.Context, int64, int64, int64) (types.DNSSyncRun, error)
	ApplySitePreview(context.Context, int64, int64, int64, string, string) error
	View(context.Context, int64) (types.DNSTemplateView, error)
	SaveSettings(context.Context, int64, types.DNSTemplateSettingsInput) (int64, error)
	SaveProviderDefaults(context.Context, int64, int64, types.DNSProviderDefaults) (int64, error)
	UpsertTemplateRecord(context.Context, int64, int64, int64, types.DNSTemplateRecord) (int64, error)
	DeleteTemplateRecord(context.Context, int64, int64, int64) (int64, error)
	ResetTemplate(context.Context, int64, int64) (int64, error)
	Preview(context.Context, int64, string, int64) (types.DNSSyncRun, error)
	ApplyPreview(context.Context, int64, int64, string, string) error
	RetryPreview(context.Context, int64, int64) (types.DNSSyncRun, error)
	ApplyZone(context.Context, int64, int64) (types.DNSSyncRun, error)
	RestoreRecord(context.Context, int64, int64) error
	SetZoneMode(context.Context, int64, types.DNSZoneModeInput) error
	SetZoneSOA(context.Context, int64, int64, *types.DNSSOASettings, *[]string) error
	ResetZone(context.Context, int64, int64, string) error
	SetSubdomainZoneMode(context.Context, int64, int64, string) error
}

type SubscriptionServices interface {
	SetSubscriptionPolicy(context.Context, auth.SessionUser, int64, json.RawMessage) error
	SetSitePolicy(context.Context, auth.SessionUser, int64, json.RawMessage) error
	ResetSitePolicy(context.Context, auth.SessionUser, int64, string) error
	UpsertSFTPIdentity(context.Context, auth.SessionUser, int64, types.SFTPIdentityInput) (int64, error)
	UpsertScheduledTask(context.Context, auth.SessionUser, int64, types.ScheduledTaskInput) (int64, error)
	UpsertMailDomain(context.Context, auth.SessionUser, int64, types.MailDomainInput) (int64, error)
	UpsertMailbox(context.Context, auth.SessionUser, int64, types.MailboxInput) (int64, error)
	UpsertMailAlias(context.Context, auth.SessionUser, int64, types.MailAliasInput) (int64, error)
	UpsertProtectedDirectory(context.Context, auth.SessionUser, int64, types.ProtectedDirectoryInput) (int64, string, error)
	DeleteSubscriptionService(context.Context, auth.SessionUser, int64, string, int64) error
	UpsertFTPAccount(context.Context, auth.SessionUser, int64, types.FTPAccountInput) (int64, string, error)
	UpsertGitRepository(context.Context, auth.SessionUser, int64, int64, types.GitRepositoryInput) (int64, error)
	ConfigureValkey(context.Context, auth.SessionUser, int64, types.ValkeyInput) (string, error)
	ReadSiteLog(context.Context, auth.SessionUser, int64, types.SiteLogRequest) (types.SiteLogResult, error)
	RunScheduledTask(context.Context, auth.SessionUser, int64, int64) (types.ScheduledTaskRun, error)
}

type StagingServices interface {
	QueueStagingOperation(context.Context, auth.SessionUser, types.StagingOperationInput) (int64, error)
}

type GitDeploymentServices interface {
	QueueGitDeployment(context.Context, auth.SessionUser, int64, int64) (int64, error)
	RotateGitWebhook(context.Context, auth.SessionUser, int64, int64) (string, error)
	TriggerGitWebhook(context.Context, int64, string) error
}

type MailManager interface {
	MailSettings(context.Context, auth.SessionUser) (types.MailSettingsView, error)
	UpdateMailSettings(context.Context, auth.SessionUser, types.MailSettingsUpdate) (types.MailSettingsView, error)
	ReconfigureMail(context.Context, auth.SessionUser) error
	MailServerStatus(context.Context, auth.SessionUser) (types.MailServerStatus, error)
	RestartMail(context.Context, auth.SessionUser) error
}

type ServerAdmin interface {
	InspectServer(context.Context) (types.ServerInventory, error)
	ControlManagedService(context.Context, types.ControlManagedServiceReq) (types.ControlManagedServiceResult, error)
}

type WorkspaceService interface {
	Search(ctx context.Context, actor auth.SessionUser, query string, limit int, customerID int64) ([]types.SearchResult, error)
	RecordAudit(ctx context.Context, event types.AuditEvent) error
	CustomerIDForSubscription(ctx context.Context, subscriptionID int64) (int64, error)
	CustomerIDForDomain(ctx context.Context, domain string) (int64, error)
	CustomerIDForBackup(ctx context.Context, backupID int64) (int64, error)
}

type FileManagerService interface {
	UploadMaxBytes() int64
	Site(context.Context, auth.SessionUser, int64) (controlfiles.Site, error)
	List(context.Context, auth.SessionUser, int64, types.FileListReq) (controlfiles.Site, types.FileListResult, error)
	Search(context.Context, auth.SessionUser, int64, types.FileSearchReq) (controlfiles.Site, types.FileSearchResult, error)
	Read(context.Context, auth.SessionUser, int64, string) (controlfiles.Site, types.FileReadResult, error)
	Write(context.Context, auth.SessionUser, int64, types.FileWriteReq) (types.FileMutationResult, error)
	Create(context.Context, auth.SessionUser, int64, types.FileCreateReq) (types.FileMutationResult, error)
	Copy(context.Context, auth.SessionUser, int64, types.FileBatchReq) (types.FileMutationResult, error)
	Move(context.Context, auth.SessionUser, int64, types.FileBatchReq) (types.FileMutationResult, error)
	Delete(context.Context, auth.SessionUser, int64, types.FileBatchReq) (types.FileMutationResult, error)
	Archive(context.Context, auth.SessionUser, int64, types.FileArchiveReq) (types.FileMutationResult, error)
	Extract(context.Context, auth.SessionUser, int64, types.FileExtractReq) (types.FileMutationResult, error)
	Chmod(context.Context, auth.SessionUser, int64, types.FileModeReq) (types.FileMutationResult, error)
	StageUpload(context.Context, io.Reader) (string, int64, error)
	Import(context.Context, auth.SessionUser, int64, string, string, bool, int64) (types.FileMutationResult, error)
	Download(context.Context, auth.SessionUser, int64, string) (controlfiles.Site, types.FileTransferResult, string, error)
	CleanupTransfer(string)
}

type ServerOptions struct {
	SiteHook                   *sitehook.Worker
	ServiceTLS                 func() types.ServiceTLSStatus
	DNSReplication             func(string, int64) (string, bool)
	DisableInstantNav          bool
	SiteCreator                SiteCreator
	DatabaseCreator            DatabaseCreator
	CertificateIssuer          CertificateIssuer
	CustomCertificateInstaller CustomCertificateInstaller
	DashboardReader            DashboardReader
	Operations                 OperationsService
	Phase6Manager              Phase6Manager
	QuotaManager               QuotaManager
	Workspace                  WorkspaceService
	DomainManager              DomainManager
	FileManager                FileManagerService
	MailManager                MailManager
	ServerAdmin                ServerAdmin
	DatabaseAdmin              DatabaseAdminService
	DatabaseManager            *DatabaseManagerProxy
	DNSTemplates               DNSTemplateManager
	NativeApps                 NativeAppService
	PHPApplications            PHPApplicationService
	WordPress                  WordPressService
	MailImports                MailImportService
	SiteRemoval                SiteRemovalManager
	WebStatistics              *webstatistics.Service
	SMTPConfigured             bool
	// SecurityDB backs the durable login throttle, TOTP state, login
	// challenges, and auth audit/alerting. Optional; without it the login
	// flow degrades to password-only with no throttle (tests).
	SecurityDB    *sql.DB
	PasskeyOrigin string
	// SecurityKeyring seals TOTP secrets at rest.
	SecurityKeyring *serveradmin.Keyring
}

type Server struct {
	siteHook           *sitehook.Worker
	ServiceTLS         func() types.ServiceTLSStatus
	DNSReplication     func(string, int64) (string, bool)
	disableInstantNav  bool
	users              UserStore
	sessions           *auth.SessionManager
	sites              SiteCreator
	databases          DatabaseCreator
	certificates       CertificateIssuer
	customCertificates CustomCertificateInstaller
	dashboard          DashboardReader
	operations         OperationsService
	phase6             Phase6Manager
	quotas             QuotaManager
	workspace          WorkspaceService
	domains            DomainManager
	files              FileManagerService
	mail               MailManager
	serverAdmin        ServerAdmin
	databaseAdmin      DatabaseAdminService
	databaseManager    *DatabaseManagerProxy
	dnsTemplates       DNSTemplateManager
	nativeApps         NativeAppService
	phpApplications    PHPApplicationService
	wordpress          WordPressService
	mailImports        MailImportService
	siteRemoval        SiteRemovalManager
	removalApprovalKey []byte
	webStatistics      *webstatistics.Service
	smtpConfigured     bool
	securityDB         *sql.DB
	passkeys           *passkeyService
	securityKeyring    *serveradmin.Keyring
	reauthLimiter      *reauthLimiter
}

func NewServer(users UserStore, sessions *auth.SessionManager, options ...ServerOptions) *Server {
	var opts ServerOptions
	if len(options) > 0 {
		opts = options[0]
	}
	return &Server{
		siteHook:          opts.SiteHook,
		disableInstantNav: opts.DisableInstantNav,
		users:             users, ServiceTLS: opts.ServiceTLS, DNSReplication: opts.DNSReplication,
		sessions:           sessions,
		sites:              opts.SiteCreator,
		databases:          opts.DatabaseCreator,
		certificates:       opts.CertificateIssuer,
		customCertificates: opts.CustomCertificateInstaller,
		dashboard:          opts.DashboardReader,
		operations:         opts.Operations,
		phase6:             opts.Phase6Manager,
		quotas:             opts.QuotaManager,
		workspace:          opts.Workspace,
		domains:            opts.DomainManager,
		files:              opts.FileManager,
		mail:               opts.MailManager,
		serverAdmin:        opts.ServerAdmin,
		databaseAdmin:      opts.DatabaseAdmin,
		databaseManager:    opts.DatabaseManager,
		dnsTemplates:       opts.DNSTemplates,
		nativeApps:         opts.NativeApps,
		phpApplications:    opts.PHPApplications,
		wordpress:          opts.WordPress,
		mailImports:        opts.MailImports,
		siteRemoval:        opts.SiteRemoval,
		removalApprovalKey: newSiteRemovalApprovalKey(),
		webStatistics:      opts.WebStatistics,
		smtpConfigured:     opts.SMTPConfigured,
		securityDB:         opts.SecurityDB,
		passkeys:           newPasskeyService(opts.PasskeyOrigin, opts.SecurityDB),
		securityKeyring:    opts.SecurityKeyring,
		reauthLimiter:      newReauthLimiter(),
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	s.registerMailImportRoutes(mux)
	s.registerAccountSecurityRoutes(mux)
	mux.Handle("GET /assets/", http.StripPrefix("/assets/", web.StaticHandler()))
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /login", s.handleLoginForm)
	mux.HandleFunc("POST /login", s.handleLogin)
	mux.HandleFunc("GET /login/2fa", s.handleTOTPChallengeForm)
	mux.HandleFunc("POST /login/2fa", s.handleTOTPChallenge)
	mux.HandleFunc("GET /account/2fa", s.handleTwoFactorPage)
	mux.HandleFunc("POST /account/2fa/setup", s.handleTwoFactorSetup)
	mux.HandleFunc("POST /account/2fa/activate", s.handleTwoFactorActivate)
	mux.HandleFunc("POST /account/2fa/disable", s.handleTwoFactorDisable)
	mux.HandleFunc("POST /account/2fa/recovery-codes", s.handleTwoFactorRecoveryCodes)
	mux.HandleFunc("POST /logout", s.handleLogout)
	mux.HandleFunc("POST /tools-settings/reauthenticate", s.handleServerReauthenticate)
	mux.HandleFunc("POST /sites", s.handleCreateSite)
	mux.HandleFunc("POST /sites/bulk", s.handleBulkSites)
	mux.HandleFunc("POST /sites/{id}/subdomains", s.handleCreateSubdomain)
	mux.HandleFunc("GET /sites/{id}/setup/status", s.handleSiteSetupStatus)
	mux.HandleFunc("POST /sites/{id}/setup/retry-ssl", s.handleRetrySetupSSL)
	mux.HandleFunc("POST /support/customers/{customerID}/sites/{id}/setup/retry-ssl", s.handleRetrySetupSSL)
	mux.HandleFunc("GET /sites/{id}/setup", s.handleSiteSetupPage)
	mux.HandleFunc("GET /support/customers/{customerID}/sites/{id}/setup/status", s.handleSiteSetupStatus)
	mux.HandleFunc("GET /support/customers/{customerID}/sites/{id}/setup", s.handleSiteSetupPage)
	mux.HandleFunc("POST /websites", s.handleCreateWebsite)
	mux.HandleFunc("POST /databases", s.handleCreateDatabase)
	s.registerDatabaseWorkspaceRoutes(mux)
	s.registerSiteRemovalRoutes(mux)
	s.registerBackupManagerRoutes(mux)
	mux.HandleFunc("POST /certificates", s.handleIssueCertificate)
	mux.HandleFunc("POST /sites/{id}/certificates/custom", s.handleInstallCustomCertificate)
	mux.HandleFunc("POST /backups", s.handleCreateBackup)
	mux.HandleFunc("POST /restores", s.handleRestoreBackup)
	mux.HandleFunc("POST /webmail", s.handleConfigureWebmail)
	mux.HandleFunc("POST /settings/mail", s.handleUpdateMailSettings)
	mux.HandleFunc("POST /settings/mail/sending", s.handleMailSending)
	mux.HandleFunc("POST /settings/mail/reconfigure", s.handleReconfigureMail)
	mux.HandleFunc("POST /settings/mail/restart", s.handleRestartMail)
	mux.HandleFunc("POST /tools-settings/inventory/refresh", s.handleRefreshServerInventory)
	mux.HandleFunc("POST /tools-settings/services/action", s.handleManagedServiceAction)
	mux.HandleFunc("GET /tools-settings/services/operations", s.handleServiceOperations)
	s.registerPhase26CoreRoutes(mux)
	s.registerPhase26OperationsRoutes(mux)
	s.registerServerSecurityRoutes(mux)
	s.registerServerBackupRoutes(mux)
	s.registerPhase26DMailRoutes(mux)
	RegisterDatabaseAdminRoutes(mux, s, s.databaseAdmin)
	RegisterDatabaseManagerRoutes(mux, s, s.databaseManager)
	mux.HandleFunc("POST /dns", s.handleConfigureDNS)
	mux.HandleFunc("POST /reconcile", s.handleReconcileSystem)
	mux.HandleFunc("POST /quotas", s.handleUpsertQuota)
	mux.HandleFunc("POST /customers", s.handleCreateCustomer)
	mux.HandleFunc("POST /customers/{id}", s.handleUpdateCustomer)
	mux.HandleFunc("POST /customers/{id}/delete", s.handleDeleteCustomer)
	mux.HandleFunc("POST /customers/login", s.handleEnableCustomerLogin)
	mux.HandleFunc("POST /customers/status", s.handleSetCustomerStatus)
	mux.HandleFunc("POST /customers/bulk-status", s.handleBulkCustomerStatus)
	mux.HandleFunc("POST /plans", s.handleUpsertPlan)
	mux.HandleFunc("POST /plans/preview", s.handlePreviewPlan)
	mux.HandleFunc("POST /plans/{id}/php-versions/preview", s.handlePreviewPlanPHPVersions)
	mux.HandleFunc("POST /plans/{id}/php-versions", s.handleUpdatePlanPHPVersions)
	mux.HandleFunc("GET /plans/{id}/sync-status", s.handlePlanSynchronization)
	mux.HandleFunc("POST /plans/status", s.handleSetPlanStatus)
	mux.HandleFunc("POST /plans/{id}/delete", s.handleDeletePlan)
	mux.HandleFunc("POST /plans/bulk-status", s.handleBulkPlanStatus)
	mux.HandleFunc("POST /addons/bulk-status", s.handleBulkAddonPlanStatus)
	mux.HandleFunc("POST /reseller-plans/bulk-status", s.handleBulkResellerPlanStatus)
	mux.HandleFunc("POST /subscriptions", s.handleAssignSubscription)
	mux.HandleFunc("POST /settings/oversell", s.handleUpdateOversellSettings)
	mux.HandleFunc("POST /settings/currency", s.handleUpdateCurrency)
	mux.HandleFunc("POST /subscriptions/onboard", s.handleOnboardSubscription)
	mux.HandleFunc("POST /subscriptions/{id}/status", s.handleSubscriptionStatus)
	mux.HandleFunc("POST /subscriptions/{id}/delete", s.handleDeleteSubscription)
	mux.HandleFunc("POST /subscriptions/{id}/delete/retry", s.handleRetrySubscriptionDeletion)
	mux.HandleFunc("POST /subscriptions/bulk-status", s.handleBulkSubscriptionStatus)
	mux.HandleFunc("POST /subscriptions/{id}/plan", s.handleSubscriptionPlan)
	mux.HandleFunc("POST /subscriptions/bulk-plan", s.handleSubscriptionPlan)
	mux.HandleFunc("POST /subscriptions/bulk-subscriber", s.handleBulkSubscriptionSubscriber)
	mux.HandleFunc("POST /sites/{id}/hosting", s.handleSiteHosting)
	mux.HandleFunc("POST /sites/{id}/php", s.handleSitePHPSettings)
	mux.HandleFunc("POST /sites/{id}/php-settings", s.handleSitePHPSettings)
	mux.HandleFunc("POST /sites/{id}/tls-auto-renew", s.handleTLSAutoRenew)
	mux.HandleFunc("POST /sites/{id}/dns-records", s.handleUpsertDNSRecord)
	mux.HandleFunc("POST /sites/{id}/dns-records/{recordID}/delete", s.handleDeleteDNSRecord)
	s.registerDNSTemplateRoutes(mux)
	mux.HandleFunc("POST /subscriptions/{id}/policy", s.handleSubscriptionPolicy)
	mux.HandleFunc("POST /sites/{id}/policy", s.handleSitePolicy)
	mux.HandleFunc("POST /subscriptions/{id}/sftp", s.handleSFTPIdentity)
	mux.HandleFunc("POST /subscriptions/{id}/scheduled-tasks", s.handleScheduledTask)
	mux.HandleFunc("POST /subscriptions/{id}/mail-domains", s.handleMailDomain)
	mux.HandleFunc("POST /subscriptions/{id}/mailboxes", s.handleMailbox)
	mux.HandleFunc("POST /subscriptions/{id}/mail-rules", s.handleMailboxRules)
	mux.HandleFunc("POST /subscriptions/{id}/mail-aliases", s.handleMailAlias)
	mux.HandleFunc("POST /subscriptions/{id}/protected-directories", s.handleProtectedDirectory)
	mux.HandleFunc("POST /subscriptions/{id}/ftp", s.handleFTPAccount)
	mux.HandleFunc("POST /subscriptions/{id}/valkey", s.handleValkey)
	mux.HandleFunc("POST /subscriptions/{id}/scheduled-tasks/{taskID}/run", s.handleRunScheduledTask)
	mux.HandleFunc("POST /sites/{id}/git", s.handleGitRepository)
	mux.HandleFunc("POST /sites/{id}/git/deploy", s.handleGitDeploy)
	mux.HandleFunc("GET /sites/{id}/git/status", s.handleGitStatus)
	mux.HandleFunc("POST /sites/{id}/git/key", s.handleGitKey)
	for _, action := range []string{"prepare", "fetch", "test", "preview", "rollback", "disconnect"} {
		mux.HandleFunc("POST /sites/{id}/git/"+action, s.handleGitWorkspaceAction(action))
	}
	mux.HandleFunc("POST /sites/{id}/git/webhook", s.handleGitWebhookRotate)
	mux.HandleFunc("POST /git/hooks/{siteID}/{token}", s.handleGitWebhook)
	mux.HandleFunc("POST /sites/{id}/staging", s.handleStagingOperation)
	mux.HandleFunc("POST /sites/{id}/native-app", s.handleNativeApp)
	mux.HandleFunc("POST /sites/{id}/php-application", s.handleConfigurePHPApplication)
	mux.HandleFunc("POST /sites/{id}/php-application/deployments", s.handleQueuePHPDeployment)
	mux.HandleFunc("POST /sites/{id}/php-application/deployments/{deploymentID}/rollback", s.handleQueuePHPRollback)
	mux.HandleFunc("POST /sites/{id}/php-application/environment", s.handleUpsertPHPEnvironment)
	mux.HandleFunc("POST /sites/{id}/php-application/environment/delete", s.handleDeletePHPEnvironment)
	mux.HandleFunc("POST /sites/{id}/php-application/workers", s.handleUpsertPHPWorker)
	mux.HandleFunc("POST /sites/{id}/php-application/workers/{workerID}/state", s.handleSetPHPWorkerState)
	mux.HandleFunc("POST /sites/{id}/php-application/workers/{workerID}/delete", s.handleDeletePHPWorker)
	mux.HandleFunc("POST /sites/{id}/php-application/reconcile", s.handleReconcilePHPApplication)
	mux.HandleFunc("POST /sites/{id}/wordpress/install", s.handleInstallWordPress)
	mux.HandleFunc("POST /sites/{id}/wordpress/operations", s.handleWordPressOperation)
	mux.HandleFunc("POST /sites/{id}/wordpress/detach", s.handleDetachWordPress)
	mux.HandleFunc("POST /sites/{id}/wordpress/uninstall", s.handleUninstallWordPress)
	mux.HandleFunc("GET /sites/{id}/logs/data", s.handleSiteLogData)
	mux.HandleFunc("POST /subscriptions/{id}/services/{kind}/{resourceID}/delete", s.handleDeleteSubscriptionService)
	s.registerFileManagerRoutes(mux)
	mux.HandleFunc("POST /plans/{id}/clone", s.handleClonePlan)
	mux.HandleFunc("POST /support/customers/{id}/enter", s.handleEnterSupport)
	mux.HandleFunc("POST /support/customers/{id}/exit", s.handleExitSupport)
	mux.HandleFunc("POST /resellers", s.handleCreateReseller)
	mux.HandleFunc("POST /resellers/{id}/branding", s.savePanelBrand)
	mux.HandleFunc("POST /resellers/status", s.handleSetResellerStatus)
	mux.HandleFunc("POST /resellers/bulk-status", s.handleBulkResellerStatus)
	mux.HandleFunc("POST /reseller-plans", s.handleUpsertResellerPlan)
	mux.HandleFunc("POST /customers/provider", s.handleTransferCustomer)
	mux.HandleFunc("POST /addons", s.handleUpsertAddonPlan)
	mux.HandleFunc("POST /subscriptions/{id}/addons", s.handleSetSubscriptionAddons)
	mux.HandleFunc("POST /subscriptions/{id}/sync", s.handleSyncSubscription)
	mux.HandleFunc("POST /subscriptions/{id}/mode", s.handleSetSubscriptionMode)
	mux.HandleFunc("GET /db", s.handleAdminer)
	mux.HandleFunc("GET /search", s.handleSearch)
	s.registerSiteAPI(mux)
	mux.HandleFunc("GET /api/workspace/tasks", s.handleTasks)
	mux.HandleFunc("GET /api/workspace/operations/preferences", s.handleOperationsPreferences)
	mux.HandleFunc("POST /api/workspace/operations/preferences", s.handleOperationsPreferences)
	mux.HandleFunc("GET /api/workspace/operations/delivery-policy", s.handleOperationsPreferences)
	mux.HandleFunc("POST /api/workspace/operations/delivery-policy", s.handleOperationsPreferences)
	mux.HandleFunc("GET /api/workspace/operations/issues/{id}/{action}", s.handleIssueRecovery)
	mux.HandleFunc("POST /api/workspace/operations/issues/{id}/{action}", s.handleIssueRecovery)
	mux.HandleFunc("GET /api/workspace/operations", s.handleOperations)
	mux.HandleFunc("GET /api/workspace/stream", s.handleOperationsStream)
	mux.HandleFunc("GET /api/workspace/operations/events", s.handleOperationEvents)
	mux.HandleFunc("GET /api/workspace/operations/{type}/{id}", s.handleOperationDetail)
	mux.HandleFunc("POST /api/workspace/operations/tasks/{id}/retry", s.handleOperationRetry)
	mux.HandleFunc("GET /api/workspace/operations/notifications/{id}", s.handleOperationNotification)
	mux.HandleFunc("POST /api/workspace/operations/notifications/read-all", s.handleOperationsReadAll)
	mux.HandleFunc("POST /api/workspace/operations/notifications/{id}/{action}", s.handleOperationReceipt)
	mux.HandleFunc("POST /api/workspace/operations/issues/{id}/acknowledge", s.handleIssueAcknowledge)
	mux.HandleFunc("GET /mail/status", s.handleMailStatus)
	mux.HandleFunc("GET /email", s.handleEmailRedirect)
	mux.HandleFunc("GET /dashboard", s.handleWorkspace("dashboard"))
	mux.HandleFunc("GET /sites", s.handleWorkspace("sites"))
	mux.HandleFunc("GET /sites/new", s.handleWorkspace("site-new"))
	mux.HandleFunc("GET /sites/{id}", s.handleWorkspace("site-detail"))
	mux.HandleFunc("GET /sites/{id}/access", s.handleSiteTool("access"))
	mux.HandleFunc("GET /sites/{id}/logs", s.handleSiteTool("logs"))
	mux.HandleFunc("GET /sites/{id}/scheduled-tasks", s.handleSiteTool("scheduled-tasks"))
	mux.HandleFunc("GET /sites/{id}/statistics", s.handleSiteTool("statistics"))
	mux.HandleFunc("POST /sites/{id}/statistics/refresh", s.handleRefreshWebStatistics)
	mux.HandleFunc("POST /sites/{id}/statistics/settings", s.handleConfigureWebStatistics)
	mux.HandleFunc("GET /sites/{id}/statistics/report", s.handleWebStatisticsReport)
	mux.HandleFunc("GET /tools-settings/web-statistics", s.handleStatisticsSettings)
	mux.HandleFunc("POST /tools-settings/web-statistics", s.handleSaveStatisticsSettings)
	mux.HandleFunc("GET /sites/{id}/git", s.handleSiteTool("git"))
	mux.HandleFunc("GET /sites/{id}/applications", s.handleSiteTool("applications"))
	mux.HandleFunc("GET /sites/{id}/wordpress", s.handleSiteTool("wordpress"))
	mux.HandleFunc("GET /sites/{id}/staging", s.handleSiteTool("staging"))
	mux.HandleFunc("GET /sites/{id}/redis", s.handleSiteTool("redis"))
	mux.HandleFunc("GET /databases", s.handleWorkspace("databases"))
	mux.HandleFunc("GET /backups", s.handleWorkspace("backups"))
	mux.HandleFunc("GET /certificates", s.handleWorkspace("certificates"))
	mux.HandleFunc("GET /mail", s.handleMailWorkspace)
	mux.HandleFunc("GET /activity", s.handleWorkspace("activity"))
	mux.HandleFunc("GET /customers", s.handleWorkspace("customers"))
	mux.HandleFunc("GET /customers/{id}", s.handleWorkspace("customer-detail"))
	mux.HandleFunc("GET /subscriptions", s.handleWorkspace("subscriptions"))
	mux.HandleFunc("GET /subscriptions/new", s.handleWorkspace("subscription-new"))
	mux.HandleFunc("GET /subscriptions/{id}", s.handleWorkspace("subscription-detail"))
	mux.HandleFunc("GET /subscriptions/{id}/access", s.handleSubscriptionTool("access"))
	mux.HandleFunc("GET /subscriptions/{id}/cache", s.handleSubscriptionTool("cache"))
	mux.HandleFunc("GET /service-plans", s.handleWorkspace("service-plans"))
	mux.HandleFunc("GET /service-plans/new", s.handleWorkspace("plan-new"))
	mux.HandleFunc("GET /service-plans/addons/new", s.handleWorkspace("addon-new"))
	mux.HandleFunc("GET /service-plans/addons/{id}", s.handleWorkspace("addon-detail"))
	mux.HandleFunc("GET /service-plans/resellers/new", s.handleWorkspace("reseller-plan-new"))
	mux.HandleFunc("GET /service-plans/resellers/{id}", s.handleWorkspace("reseller-plan-detail"))
	mux.HandleFunc("GET /service-plans/{id}", s.handleWorkspace("plan-detail"))
	mux.HandleFunc("GET /tools-settings", s.handleWorkspace("tools-settings"))
	mux.HandleFunc("GET /tools-settings/dns", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/server", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/capacity", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/currency", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/mail-server", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/php", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/security", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/backups", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/readiness", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/hosting-controls", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/migration", s.handleServerAdminWorkspace)
	mux.HandleFunc("POST /tools-settings/migration", s.handleServerAdminWorkspace)
	mux.HandleFunc("POST /tools-settings/migration/transfer", s.stageMigration)
	mux.HandleFunc("GET /tools-settings/extensions", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/extensions/{filename}", s.downloadExtension)
	mux.HandleFunc("POST /tools-settings/extensions/preferences", s.setIntegrationPreference)
	mux.HandleFunc("GET /tools-settings/components", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/services", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/logs", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/mail", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/databases", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/operations", s.handleServerAdminWorkspace)
	mux.HandleFunc("GET /tools-settings/inventory", s.handleServerInventory)
	mux.HandleFunc("GET /tools-settings/status", s.handleServerInventory)
	mux.HandleFunc("GET /resellers", s.handleWorkspace("resellers"))
	mux.HandleFunc("GET /resellers/{id}", s.handleWorkspace("reseller-detail"))
	mux.HandleFunc("GET /reseller-plans", s.handleWorkspace("reseller-plans"))
	mux.HandleFunc("GET /my-resources", s.handleWorkspace("my-resources"))
	mux.HandleFunc("GET /support/customers/{customerID}/sites/{id}", s.handleSupportObject("sites", ""))
	mux.HandleFunc("GET /support/customers/{customerID}/sites/{id}/{tool}", s.handleSupportObject("sites", "tool"))
	mux.HandleFunc("GET /support/customers/{customerID}/sites/{id}/git/status", s.handleGitStatus)
	mux.HandleFunc("GET /support/customers/{customerID}/subscriptions/{id}", s.handleSupportObject("subscriptions", ""))
	mux.HandleFunc("GET /support/customers/{customerID}/{page}", s.handleSupportWorkspace)
	mux.HandleFunc("GET /{$}", s.handleRoot)
	return securityHeaders(prefetchRequests(userFacingErrors(sameOriginPostGuard(limitPostBody(csrfGuard(s.fragmentRequests(mux)), s.files)))))
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/dashboard", http.StatusSeeOther)
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	// Line 1 must stay exactly "ok": external probes grep it line-based.
	fmt.Fprintln(w, "ok")
	fmt.Fprintf(w, "version=%s\n", version.String())
}

func (s *Server) handleLoginForm(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	renderPage(w, r, web.LoginPage(web.SignInView{PasskeyToken: s.loginPasskeyToken(w, r), Error: takeFormError(w, r)}))
}

// handleLogin lives in login_security.go together with the throttle, TOTP
// challenge, and enrollment flow.

func (s *Server) dashboardActions(user auth.SessionUser) web.DashboardActions {
	selfService := user.Role == auth.RoleAdmin || user.Role == auth.RoleClient || user.Role == auth.RoleReseller
	return web.DashboardActions{
		CanCreateSite:       selfService && s.sites != nil,
		CanUseWordPress:     selfService && s.sites != nil && s.wordpress != nil,
		CanCreateDatabase:   selfService && s.databases != nil,
		CanIssueCertificate: selfService && s.certificates != nil,
		CanUsePhase6:        selfService && s.phase6 != nil,
		CanManageQuotas:     (user.Role == auth.RoleAdmin || user.Role == auth.RoleReseller) && s.quotas != nil,
		CanUseFileManager:   selfService && s.files != nil,
	}
}

func (s *Server) handleWorkspace(route string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(servertiming.WithRecorder(r.Context()))
		user, ok := s.currentUser(w, r)
		if !ok {
			return
		}
		if !workspaceRouteAllowed(user.Role, route) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		tab := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("tab")))
		if tab == "" {
			tab = "overview"
		}
		if !validWorkspaceTab(route, tab) {
			tab = "overview"
		}
		_, keepShell := workspaceFragmentTarget(r)
		data, err := s.loadDashboardSections(workspaceServiceContext(r.Context(), route, r.PathValue("id")), user, workspaceSections(r, route, tab, 0, !keepShell))
		if err != nil {
			http.Error(w, "Could not load workspace", http.StatusInternalServerError)
			return
		}
		data.Notice, data.NoticeKind = workspaceNotice(w, r)
		view := web.WorkspaceView{Route: route, Title: dashboardTitle(user.Role), CSRFToken: csrfToken(r)}
		if user.Role == auth.RoleAdmin && s.ServiceTLS != nil && (route == "certificates" || r.URL.Path == "/tools-settings/mail-server") {
			view.ServiceTLS = s.ServiceTLS()
		}
		s.applyRemovalNotice(r, user, &data, 0)
		if raw := r.PathValue("id"); raw != "" {
			view.DetailID, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || view.DetailID <= 0 {
				http.NotFound(w, r)
				return
			}
		}
		view.SelectedSubscription = parseQueryInt64(r, "subscription_id")
		if route == "site-new" {
			if user.Role == auth.RoleAdmin && r.URL.Query().Has("migration_domain") {
				view.SiteCreateDomain = r.URL.Query().Get("migration_domain")
				view.SiteCreatePHP = r.URL.Query().Get("migration_php")
				requestSSL := false
				view.SiteCreateSSL = &requestSSL
			}
			view.SiteCreateKind = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type")))
			if view.SiteCreateKind == "wordpress" && s.wordpress == nil {
				view.SiteCreateKind = "php"
			}
		}
		view.PlanType = strings.TrimSpace(r.URL.Query().Get("type"))
		if user.Role != auth.RoleAdmin && view.PlanType == "reseller" {
			view.PlanType = "hosting"
		}
		view.PlanTab = strings.TrimSpace(r.URL.Query().Get("tab"))
		view.SearchQuery = strings.TrimSpace(r.URL.Query().Get("q"))
		view.StatusFilter = strings.TrimSpace(r.URL.Query().Get("status"))
		view.ProviderFilter = strings.TrimSpace(r.URL.Query().Get("provider"))
		view.CloneFrom = parseQueryInt64(r, "clone_from")
		view.WordPressPlan = route == "plan-new" && view.CloneFrom == 0 && r.URL.Query().Get("preset") == "wordpress"
		view.Tab = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("tab")))
		view.Drawer = workspaceDrawerID(r.URL.Query().Get("drawer"))
		if user.Role == auth.RoleAdmin && view.SupportCustomerID == 0 {
			if runtime := r.URL.Query().Get("runtime"); runtime == "node" || runtime == "python" {
				view.NativeRuntime = runtime
			}
		}
		view.ApplicationTab = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("app_tab")))
		view.WordPressTab = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("wp_tab")))
		view.LogSource = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("source")))
		if route == "tools-settings" {
			view.SettingsFocus = strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/tools-settings"), "/")
			if view.SettingsFocus == "readiness" {
				if user.Role != auth.RoleAdmin || view.SupportCustomerID != 0 {
					http.Error(w, "Forbidden", http.StatusForbidden)
					return
				}
				w.Header().Set("Cache-Control", "private, no-store")
				var inventory *types.ServerInventory
				fresh := false
				if reader, ok := s.serverAdmin.(interface {
					CachedServerInventory(context.Context) (*types.ServerInventory, bool)
				}); ok {
					inventory, fresh = reader.CachedServerInventory(r.Context())
				}
				view.Production, err = readiness.Inspect(r.Context(), s.securityDB, inventory, fresh)
				if err != nil {
					view.Production = readiness.Report{}
				}
			}
			if view.SettingsFocus == "security" && user.Role == auth.RoleAdmin {
				if manager, ok := s.serverAdmin.(siteScanManager); ok {
					if domain := site.NormalizeDomain(r.URL.Query().Get("domain")); site.ValidateDomain(domain) == nil {
						view.MalwareDomain = domain
					}
					scans, scanErr := manager.RecentSiteScans(r.Context())
					view.MalwareScans, view.MalwareAvailable = scans, scanErr == nil
				}
			}
		}
		if view.Tab == "" {
			view.Tab = "overview"
		}
		if !validWorkspaceTab(route, view.Tab) || (route == "site-detail" && !deliveryTabAllowed(data, view.DetailID, view.Tab)) {
			view.Tab = "overview"
		}
		if !s.loadBackupManager(w, r, user, &data, &view) {
			return
		}
		if route == "subscription-new" {
			view.NewCustomer = r.URL.Query().Get("customer_mode") == "new"
			view.DetailID = parseQueryInt64(r, "customer_id")
		}
		if route == "tools-settings" && view.SettingsFocus == "migration" && r.Method == http.MethodPost {
			w.Header().Set("Cache-Control", "private, no-store")
			view.Migration = migrationPreview(r, data)
		}
		if route == "tools-settings" && view.SettingsFocus == "mail-server" && user.Role == auth.RoleAdmin {
			if s.mail == nil {
				view.MailSettingsError = "Mail management is not configured."
			} else {
				view.MailSettings, err = s.mail.MailSettings(r.Context(), user)
				if err != nil {
					view.MailSettingsError = "Mail settings could not be loaded."
				} else {
					s.loadMailServerChecks(r, user, &view)
				}
			}
		}
		if route == "tools-settings" && view.SettingsFocus == "dns" && user.Role == auth.RoleAdmin && s.dnsTemplates != nil {
			view.DNSSettings, err = s.dnsTemplates.View(r.Context(), parseQueryInt64(r, "run"))
			view.DNSSettings.Addresses.SelectedSite = parseQueryInt64(r, "site_id")
			if err != nil {
				view.DNSSettingsError = "DNS settings could not be loaded."
			}
			if manager, ok := s.dnsTemplates.(dnsDomainPreviewer); ok && err == nil {
				view.DNSPreviewDomains, err = manager.PreviewDomains(r.Context())
				if err != nil {
					view.DNSDomainPreviewError = "Hosted domains could not be loaded."
				}
				if siteID := parseQueryInt64(r, "preview_site"); siteID > 0 {
					preview, loadErr := manager.DomainPreview(r.Context(), siteID)
					if loadErr != nil {
						view.DNSDomainPreviewError = "This domain preview is unavailable."
					} else {
						view.DNSDomainPreview = &preview
					}
				}
			}
		}
		if !workspaceDetailVisible(route, view.DetailID, data) {
			http.NotFound(w, r)
			return
		}
		if err := s.loadSubscriptionContents(r.Context(), user, data, &view); err != nil {
			http.Error(w, "Could not load what this subscription contains", http.StatusInternalServerError)
			return
		}
		s.loadUsageTrend(r, data, &view)
		s.loadDNSCheck(r, user.ID, data, &view)
		applyCertificateQueuedNotice(r, route, view.DetailID, &data)
		if route == "site-detail" && view.Tab == "mail" && !s.loadMailClientWorkspace(w, r, user, data, &view) {
			return
		}
		if route == "site-detail" && view.Tab == "api" {
			s.loadSiteAPI(r.Context(), user, &view)
		}
		if route == "site-detail" && view.Tab == "applications" {
			if !s.loadPHPApplicationWorkspace(w, r, user, view.DetailID, &view) {
				return
			}
		}
		if route == "site-detail" && view.Tab == "wordpress" {
			if !s.loadWordPressWorkspace(w, r, user, view.DetailID, &view) {
				return
			}
		}
		if route == "site-detail" && view.Tab == "mail-imports" {
			if !s.loadMailImportWorkspace(w, r, user, view.DetailID, &view) {
				return
			}
		}
		if route == "site-detail" && view.Tab == "overview" && user.Role == auth.RoleAdmin && view.SupportCustomerID == 0 {
			if manager, ok := s.serverAdmin.(siteScanManager); ok {
				for _, current := range data.Sites {
					if current.ID == view.DetailID && manager.CanScanWebsite(r.Context(), current.Domain, current.ID) {
						view.MalwareDomain = current.Domain
						break
					}
				}
			}
		}
		if route == "site-detail" && view.Tab == "overview" && s.wordpress != nil {
			if workspace, loadErr := s.wordpress.Workspace(r.Context(), user, view.DetailID); loadErr == nil {
				view.WordPress = &workspace
			}
		}
		if route == "site-detail" && view.Tab == "statistics" {
			if !s.loadWebStatistics(w, r, user, view.DetailID, &view) {
				return
			}
		}
		components := route == "tools-settings" && user.Role == auth.RoleAdmin && view.SettingsFocus == "components"
		if components || ((route == "databases" || (route == "site-detail" && view.Tab == "databases")) && len(data.Databases) > 0) {
			view.ManagerAdmin = user.Role == auth.RoleAdmin
			p := s.databaseManager
			view.ManagerReady = p != nil && p.service != nil && len(p.key) >= 32 && p.ready(r.Context())
		}
		if components {
			// A recheck must never present the dashboard's last known values
			// as fresh. Keep service and bridge results independent of this probe.
			data.Capabilities = types.RuntimeCapabilities{}
			data.CapabilityLoadError = "runtime capabilities unavailable"
			if s.phpApplications != nil {
				ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
				caps, probeErr := s.phpApplications.RuntimeCapabilities(ctx)
				cancel()
				if probeErr == nil {
					data.Capabilities = sanitizedPHPCapabilities(caps)
					data.CapabilityLoadError = ""
				}
			}
			if s.serverAdmin != nil {
				ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
				inventory, inspectErr := s.serverAdmin.InspectServer(ctx)
				cancel()
				if inspectErr == nil || errors.Is(inspectErr, serveradmin.ErrInventoryCacheFallback) {
					view.ServerPulse = &inventory
					view.ServerPulseFresh = inspectErr == nil
				}
			}
			view.ComponentsChecked = time.Now().UTC()
			if r.URL.Query().Get("updates") == "check" && !isPrefetchRequest(r) {
				var state types.UpdateState
				inspectErr := errors.New("package inventory unavailable")
				if reader, ok := s.serverAdmin.(serverAdminCoreReader); ok {
					ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
					state, inspectErr = reader.InspectUpdates(ctx)
					cancel()
				}
				view.ComponentUpdates = web.NewComponentMaintenance(state, time.Now().UTC(), inspectErr)
			}
		}
		if route == "tools-settings" && view.SettingsFocus == "php" {
			if !s.loadPHPRuntimeInventory(w, r, &view) {
				return
			}
		}
		if user.Role == auth.RoleAdmin && view.Route == "dashboard" && s.serverAdmin != nil {
			if pulseReader, ok := s.serverAdmin.(interface {
				CachedServerInventory(context.Context) (*types.ServerInventory, bool)
			}); ok {
				view.ServerPulse, view.ServerPulseFresh = pulseReader.CachedServerInventory(r.Context())
			}
		}
		if user.Role == auth.RoleAdmin && view.Route == "dashboard" {
			view.Setup = s.serverSetup(r.Context(), user)
		}
		s.renderRoutedPage(w, r, web.RouteTitle(route), user, data, s.dashboardActions(user), view)
	}
}

func (s *Server) handleSiteTool(tab string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		clone := r.Clone(r.Context())
		query := clone.URL.Query()
		query.Set("tab", tab)
		clone.URL.RawQuery = query.Encode()
		s.handleWorkspace("site-detail")(w, clone)
	}
}

func parseBoundedQueryInt(r *http.Request, name string, fallback, minimum, maximum int) int {
	value, err := strconv.Atoi(strings.TrimSpace(r.URL.Query().Get(name)))
	if err != nil || value < minimum || value > maximum {
		return fallback
	}
	return value
}

func (s *Server) handleSubscriptionTool(tab string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		clone := r.Clone(r.Context())
		query := clone.URL.Query()
		query.Set("tab", tab)
		clone.URL.RawQuery = query.Encode()
		s.handleWorkspace("subscription-detail")(w, clone)
	}
}

func (s *Server) handleSupportObject(page, toolParam string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		clone := r.Clone(r.Context())
		clone.SetPathValue("page", page)
		if toolParam != "" {
			tool := strings.ToLower(strings.TrimSpace(r.PathValue(toolParam)))
			if page != "sites" || !validWorkspaceTab("site-detail", tool) {
				http.NotFound(w, r)
				return
			}
			query := clone.URL.Query()
			query.Set("tab", tool)
			clone.URL.RawQuery = query.Encode()
		}
		s.handleSupportWorkspace(w, clone)
	}
}

func (s *Server) handleSupportWorkspace(w http.ResponseWriter, r *http.Request) {
	r = r.WithContext(servertiming.WithRecorder(r.Context()))
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	customerID, err := strconv.ParseInt(r.PathValue("customerID"), 10, 64)
	if err != nil || customerID <= 0 {
		http.NotFound(w, r)
		return
	}
	page := strings.TrimSpace(r.PathValue("page"))
	if page == "" {
		page = "dashboard"
	}
	detailID := int64(0)
	if raw := strings.TrimSpace(r.PathValue("id")); raw != "" {
		detailID, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || detailID <= 0 {
			http.NotFound(w, r)
			return
		}
		switch page {
		case "sites":
			page = "site-detail"
		case "subscriptions":
			page = "subscription-detail"
		default:
			http.NotFound(w, r)
			return
		}
	}
	if !workspaceRouteAllowed(auth.RoleClient, page) {
		http.NotFound(w, r)
		return
	}
	tab := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("tab")))
	if !validWorkspaceTab(page, tab) {
		tab = "overview"
	}
	_, keepShell := workspaceFragmentTarget(r)
	data, err := s.loadDashboardSections(workspaceServiceContext(r.Context(), page, strconv.FormatInt(detailID, 10)), user, workspaceSections(r, page, tab, customerID, !keepShell))
	if err != nil {
		http.Error(w, "Could not load support workspace", http.StatusInternalServerError)
		return
	}
	name := ""
	for _, customer := range data.Customers {
		if customer.ID == customerID {
			name = customer.DisplayName
			if name == "" {
				name = customer.Email
			}
			break
		}
	}
	if name == "" {
		http.NotFound(w, r)
		return
	}
	data = filterDashboardForCustomer(data, customerID)
	data.Notice, data.NoticeKind = workspaceNotice(w, r)
	s.applyRemovalNotice(r, user, &data, customerID)
	if !workspaceDetailVisible(page, detailID, data) {
		http.NotFound(w, r)
		return
	}
	if page == "site-detail" && !deliveryTabAllowed(data, detailID, tab) {
		tab = "overview"
	}
	applyCertificateQueuedNotice(r, page, detailID, &data)
	view := web.WorkspaceView{Route: page, Title: "Support view", DetailID: detailID, Tab: tab, Drawer: workspaceDrawerID(r.URL.Query().Get("drawer")), ApplicationTab: strings.ToLower(strings.TrimSpace(r.URL.Query().Get("app_tab"))), WordPressTab: strings.ToLower(strings.TrimSpace(r.URL.Query().Get("wp_tab"))), LogSource: strings.ToLower(strings.TrimSpace(r.URL.Query().Get("source"))), CSRFToken: csrfToken(r), SupportCustomerID: customerID, SupportCustomerName: name}
	if !s.loadBackupManager(w, r, user, &data, &view) {
		return
	}
	if page == "site-detail" && tab == "mail" && !s.loadMailClientWorkspace(w, r, user, data, &view) {
		return
	}
	if page == "site-new" {
		view.SelectedSubscription = parseQueryInt64(r, "subscription_id")
		if view.SelectedSubscription > 0 && !workspaceDetailVisible("subscription-detail", view.SelectedSubscription, data) {
			http.NotFound(w, r)
			return
		}
		view.SiteCreateKind = strings.ToLower(strings.TrimSpace(r.URL.Query().Get("type")))
		if view.SiteCreateKind == "wordpress" && s.wordpress == nil {
			view.SiteCreateKind = "php"
		}
	}
	s.loadUsageTrend(r, data, &view)
	s.loadDNSCheck(r, user.ID, data, &view)
	if page == "site-detail" && tab == "applications" {
		if !s.loadPHPApplicationWorkspace(w, r, user, detailID, &view) {
			return
		}
	}
	if page == "site-detail" && tab == "wordpress" {
		if !s.loadWordPressWorkspace(w, r, user, detailID, &view) {
			return
		}
	}
	if page == "site-detail" && tab == "mail-imports" {
		if !s.loadMailImportWorkspace(w, r, user, detailID, &view) {
			return
		}
	}
	if page == "site-detail" && tab == "overview" && s.wordpress != nil {
		if workspace, loadErr := s.wordpress.Workspace(r.Context(), user, detailID); loadErr == nil {
			view.WordPress = &workspace
		}
	}
	if page == "site-detail" && tab == "statistics" {
		if !s.loadWebStatistics(w, r, user, detailID, &view) {
			return
		}
	}
	if (page == "databases" || (page == "site-detail" && tab == "databases")) && len(data.Databases) > 0 {
		p := s.databaseManager
		view.ManagerReady = p != nil && p.service != nil && len(p.key) >= 32 && p.ready(r.Context())
	}
	s.renderRoutedPage(w, r, "Support · "+name, user, data, s.dashboardActions(auth.SessionUser{Role: auth.RoleClient}), view)
}

func workspaceDrawerID(raw string) string {
	if len(raw) == 0 || len(raw) > 128 {
		return ""
	}
	for _, c := range raw {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return ""
		}
	}
	return raw
}

// Keep bookmarked domain tools consistent with the current delivery mode.
func deliveryTabAllowed(data dashboard.Data, id int64, tab string) bool {
	for _, item := range data.Sites {
		if item.ID != id || item.Delivery.Mode == "" {
			continue
		}
		if tab == "mail-imports" {
			tab = "mail"
		}
		return slices.Contains(item.Delivery.DomainTools(true), tab)
	}
	return true
}

func validWorkspaceTab(route, tab string) bool {
	if route == "activity" {
		return map[string]bool{"overview": true, "issues": true, "tasks": true, "history": true, "inbox": true, "preferences": true}[tab]
	}
	if route == "subscription-detail" {
		return map[string]bool{"overview": true, "resources": true, "access": true, "cache": true, "mail": true, "tasks": true, "backups": true, "activity": true, "delete": true}[tab]
	}
	if route == "site-detail" {
		return map[string]bool{"overview": true, "access": true, "hosting": true, "php": true, "logs": true, "scheduled-tasks": true, "api": true, "statistics": true, "git": true, "applications": true, "wordpress": true, "staging": true, "redis": true, "mail": true, "mail-imports": true, "dns": true, "ssl": true, "databases": true, "backups": true}[tab]
	}
	return map[string]bool{"overview": true, "hosting": true, "php": true, "dns": true, "ssl": true, "databases": true, "backups": true}[tab]
}

func workspaceDetailVisible(route string, id int64, data dashboard.Data) bool {
	switch route {
	case "site-detail", "site-files", "site-file-edit":
		for _, item := range data.Sites {
			if item.ID == id {
				return true
			}
		}
		return false
	case "customer-detail":
		for _, item := range data.Customers {
			if item.ID == id {
				return true
			}
		}
		return false
	case "subscription-detail":
		for _, item := range data.Subscriptions {
			if item.ID == id {
				return true
			}
		}
		return false
	case "plan-detail":
		for _, item := range data.Plans {
			if item.ID == id {
				return true
			}
		}
		return false
	case "addon-detail":
		for _, item := range data.AddonPlans {
			if item.ID == id {
				return true
			}
		}
		return false
	case "reseller-detail":
		for _, item := range data.Resellers {
			if item.ID == id {
				return true
			}
		}
		return false
	case "reseller-plan-detail":
		for _, item := range data.ResellerPlans {
			if item.ID == id {
				return true
			}
		}
		return false
	default:
		return true
	}
}

func filterDashboardForCustomer(data dashboard.Data, customerID int64) dashboard.Data {
	sites := make([]dashboard.Site, 0)
	siteIDs := make(map[int64]bool)
	for _, item := range data.Sites {
		if item.CustomerID == customerID {
			sites = append(sites, item)
			siteIDs[item.ID] = true
		}
	}
	databases := make([]dashboard.Database, 0)
	for _, item := range data.Databases {
		if item.CustomerID == customerID {
			databases = append(databases, item)
		}
	}
	subscriptions := make([]types.SubscriptionSummary, 0)
	subscriptionIDs := make(map[int64]bool)
	for _, item := range data.Subscriptions {
		if item.CustomerID == customerID {
			subscriptions = append(subscriptions, item)
			subscriptionIDs[item.ID] = true
		}
	}
	backups := make([]dashboard.Backup, 0)
	backupIDs := make(map[int64]bool)
	for _, item := range data.Phase6.Backups {
		if subscriptionIDs[item.SubscriptionID] || (item.SubscriptionID == 0 && siteIDs[item.SiteID]) {
			backups = append(backups, item)
			backupIDs[item.ID] = true
		}
	}
	restores := make([]dashboard.RestoreRun, 0)
	for _, item := range data.Phase6.Restores {
		if subscriptionIDs[item.SubscriptionID] || (item.SubscriptionID == 0 && backupIDs[item.BackupID]) {
			restores = append(restores, item)
		}
	}
	zones := make([]dashboard.DNSZone, 0)
	zoneIDs := make(map[int64]bool)
	for _, item := range data.Phase6.DNSZones {
		if siteIDs[item.SiteID] {
			zones = append(zones, item)
			zoneIDs[item.ID] = true
		}
	}
	dnsRecords := make([]types.DNSRecord, 0)
	for _, item := range data.Phase6.DNSRecords {
		if zoneIDs[item.ZoneID] {
			dnsRecords = append(dnsRecords, item)
		}
	}
	webmailHosts := make([]dashboard.WebmailHost, 0)
	for _, item := range data.SubscriptionServices.WebmailHosts {
		if subscriptionIDs[item.SubscriptionID] && siteIDs[item.SiteID] {
			webmailHosts = append(webmailHosts, item)
		}
	}
	accounts := make([]types.SubscriptionSystemAccount, 0)
	for _, item := range data.SubscriptionServices.Accounts {
		if subscriptionIDs[item.SubscriptionID] {
			accounts = append(accounts, item)
		}
	}
	sftp := make([]dashboard.SFTPIdentity, 0)
	for _, item := range data.SubscriptionServices.SFTP {
		if subscriptionIDs[item.SubscriptionID] {
			sftp = append(sftp, item)
		}
	}
	tasks := make([]dashboard.ScheduledTask, 0)
	for _, item := range data.SubscriptionServices.Tasks {
		if subscriptionIDs[item.SubscriptionID] {
			tasks = append(tasks, item)
		}
	}
	mailDomains := make([]dashboard.MailDomain, 0)
	for _, item := range data.SubscriptionServices.MailDomains {
		if subscriptionIDs[item.SubscriptionID] {
			mailDomains = append(mailDomains, item)
		}
	}
	mailboxes := make([]dashboard.Mailbox, 0)
	for _, item := range data.SubscriptionServices.Mailboxes {
		if subscriptionIDs[item.SubscriptionID] {
			mailboxes = append(mailboxes, item)
		}
	}
	mailAliases := make([]dashboard.MailAlias, 0)
	for _, item := range data.SubscriptionServices.MailAliases {
		if subscriptionIDs[item.SubscriptionID] {
			mailAliases = append(mailAliases, item)
		}
	}
	ftp := make([]types.FTPAccount, 0)
	for _, item := range data.SubscriptionServices.FTP {
		if subscriptionIDs[item.SubscriptionID] && (item.SiteID == 0 || siteIDs[item.SiteID]) {
			ftp = append(ftp, item)
		}
	}
	gitRepositories := make([]types.GitRepository, 0)
	gitRepositoryIDs := make(map[int64]bool)
	for _, item := range data.SubscriptionServices.Git {
		if siteIDs[item.SiteID] {
			gitRepositories = append(gitRepositories, item)
			gitRepositoryIDs[item.ID] = true
		}
	}
	gitDeployments := make([]types.GitDeployment, 0)
	for _, item := range data.SubscriptionServices.GitDeployments {
		if gitRepositoryIDs[item.RepositoryID] {
			gitDeployments = append(gitDeployments, item)
		}
	}
	protectedDirectories := make([]types.ProtectedDirectory, 0)
	for _, item := range data.SubscriptionServices.ProtectedDirectories {
		if siteIDs[item.SiteID] {
			protectedDirectories = append(protectedDirectories, item)
		}
	}
	valkey := make([]types.ValkeyInstance, 0)
	for _, item := range data.SubscriptionServices.Valkey {
		if subscriptionIDs[item.SubscriptionID] {
			valkey = append(valkey, item)
		}
	}
	staging := make([]types.StagingOperation, 0)
	for _, item := range data.SubscriptionServices.Staging {
		if siteIDs[item.SourceSiteID] && siteIDs[item.TargetSiteID] {
			staging = append(staging, item)
		}
	}
	taskIDs := make(map[int64]bool)
	for _, item := range tasks {
		taskIDs[item.ID] = true
	}
	taskRuns := make([]types.ScheduledTaskRun, 0)
	for _, item := range data.SubscriptionServices.TaskRuns {
		if taskIDs[item.TaskID] {
			taskRuns = append(taskRuns, item)
		}
	}
	siteUsage := make([]dashboard.SiteUsage, 0)
	for _, item := range data.SubscriptionServices.SiteUsage {
		if siteIDs[item.SiteID] {
			siteUsage = append(siteUsage, item)
		}
	}
	sitePolicies := make([]dashboard.SitePolicy, 0)
	for _, item := range data.SubscriptionServices.SitePolicies {
		if subscriptionIDs[item.SubscriptionID] && siteIDs[item.SiteID] {
			sitePolicies = append(sitePolicies, item)
		}
	}
	audit := make([]types.AuditEvent, 0)
	for _, item := range data.AuditEvents {
		if item.CustomerID == customerID {
			audit = append(audit, item)
		}
	}
	var customers []types.Customer
	var resellerID int64
	for _, customer := range data.Customers {
		if customer.ID == customerID {
			customers = append(customers, customer)
			resellerID = customer.ResellerID
			break
		}
	}
	var resellers []types.Reseller
	for _, reseller := range data.Resellers {
		if reseller.ID == resellerID {
			resellers = append(resellers, reseller)
			break
		}
	}
	var usage []types.SubscriptionUsage
	for _, row := range data.SubscriptionUsage {
		if subscriptionIDs[row.SubscriptionID] {
			usage = append(usage, row)
		}
	}
	var alerts []types.UsageAlert
	for _, alert := range data.UsageAlerts {
		if subscriptionIDs[alert.SubscriptionID] {
			alerts = append(alerts, alert)
		}
	}
	var quotas []controlquota.Summary
	for _, quota := range data.Quotas {
		if subscriptionIDs[quota.SubscriptionID] {
			quotas = append(quotas, quota)
		}
	}
	data.Customers = customers
	data.Resellers = resellers
	data.SubscriptionUsage = usage
	data.UsageAlerts = alerts
	data.Quotas = quotas
	data.Sites = sites
	data.Databases = databases
	data.Subscriptions = subscriptions
	data.AuditEvents = audit
	data.Phase6 = dashboard.Phase6Data{Backups: backups, Restores: restores, DNSZones: zones, DNSRecords: dnsRecords}
	data.SubscriptionServices = dashboard.SubscriptionServicesData{
		Accounts: accounts, SFTP: sftp, Tasks: tasks, MailDomains: mailDomains,
		Mailboxes: mailboxes, MailAliases: mailAliases, WebmailHosts: webmailHosts,
		ProtectedDirectories: protectedDirectories, SitePolicies: sitePolicies,
		FTP: ftp, Git: gitRepositories, GitDeployments: gitDeployments, Valkey: valkey, Staging: staging,
		TaskRuns: taskRuns, SiteUsage: siteUsage,
	}
	return data
}

func (s *Server) loadDashboard(ctx context.Context, user auth.SessionUser) (dashboard.Data, error) {
	return s.loadDashboardSections(ctx, user, dashboard.LoadAll)
}

func (s *Server) loadDashboardSections(ctx context.Context, user auth.SessionUser, sections dashboard.LoadSection) (data dashboard.Data, err error) {
	defer func() {
		if err == nil && s.ServiceTLS != nil {
			data.VerifiedWebmail = s.ServiceTLS().VerifiedLogin()
		}
	}()
	started := time.Now()
	defer func() { servertiming.Record(ctx, "load", time.Since(started)) }()
	servertiming.Record(ctx, "caps", 0)
	if s.dashboard == nil {
		return dashboard.Data{}, nil
	}
	if reader, ok := s.dashboard.(RouteDashboardReader); ok {
		return reader.GetDashboardSections(ctx, user, sections)
	}
	return s.dashboard.GetDashboard(ctx, user)
}

func workspaceSections(r *http.Request, route, tab string, supportID int64, includeShell bool) dashboard.LoadSection {
	sections := sectionsForRoute(route, tab, supportID, includeShell)
	if route == "tools-settings" {
		switch r.URL.Path {
		case "/tools-settings/readiness":
			sections |= dashboard.LoadPlansAndSettings | dashboard.LoadResellers | dashboard.LoadSubscriptions | dashboard.LoadCapabilities
		case "/tools-settings/hosting-controls":
			sections |= dashboard.LoadPlansAndSettings | dashboard.LoadResellers
		case "/tools-settings", "/tools-settings/currency":
			sections |= dashboard.LoadPlansAndSettings
		case "/tools-settings/capacity":
			sections |= dashboard.LoadPlansAndSettings | dashboard.LoadQuotas
		case "/tools-settings/migration":
			sections |= dashboard.LoadSites | dashboard.LoadCapabilities
		case "/tools-settings/components":
			// The dedicated live probe also supplies the shell's capabilities.
			sections &^= dashboard.LoadCapabilities
		}
	}
	if route == "site-detail" && !isPrefetchRequest(r) && (tab == "dns" || tab == "ssl") {
		sections |= dashboard.LoadServices
	}
	if route == "site-new" && strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("type")), "mail") {
		sections |= dashboard.LoadServices
	}
	return sections
}

// serverSetup reads whether a new server's basics are in place. Home leaves out
// the server steps when any of them cannot be read, rather than guess.
func (s *Server) serverSetup(ctx context.Context, user auth.SessionUser) *web.ServerSetup {
	backups, ok := s.serverAdmin.(serverBackupService)
	if !ok || s.mail == nil || s.dnsTemplates == nil {
		return nil
	}
	template, err := s.dnsTemplates.View(ctx, 0)
	if err != nil {
		return nil
	}
	mail, err := s.mail.MailSettings(ctx, user)
	if err != nil {
		return nil
	}
	destinations, err := backups.ListBackupDestinations(ctx)
	if err != nil {
		return nil
	}
	return &web.ServerSetup{
		Nameservers:       template.ProviderDefaults.PrimaryNameserver != "" && template.ProviderDefaults.SecondaryNameserver != "",
		MailHostname:      mail.MailHostname != "",
		BackupDestination: len(destinations) > 0,
	}
}

func sectionsForRoute(route, tab string, supportID int64, includeShell bool) dashboard.LoadSection {
	var sections dashboard.LoadSection
	switch route {
	case "dashboard":
		sections = dashboard.LoadSites | dashboard.LoadDatabases | dashboard.LoadSubscriptions |
			dashboard.LoadPhase6 | dashboard.LoadServices | dashboard.LoadUsage |
			dashboard.LoadCapabilities | dashboard.LoadPlansAndSettings | dashboard.LoadQuotas |
			dashboard.LoadCustomers | dashboard.LoadResellerPlans
	case "sites":
		sections = dashboard.LoadSites | dashboard.LoadSubscriptions
	case "site-new":
		sections = dashboard.LoadSubscriptions | dashboard.LoadCapabilities | dashboard.LoadSites | dashboard.LoadCustomers
	case "site-detail":
		sections = dashboard.LoadSites | dashboard.LoadSubscriptions | dashboard.LoadCapabilities | dashboard.LoadPhase6
		if tab == "" {
			tab = "overview"
		}
		switch tab {
		case "overview":
			sections |= dashboard.LoadDatabases | dashboard.LoadUsage | dashboard.LoadServices
		case "hosting", "php", "access", "logs", "scheduled-tasks", "statistics", "git", "applications", "staging", "redis":
			sections |= dashboard.LoadServices
		case "mail":
			sections |= dashboard.LoadServices | dashboard.LoadUsage | dashboard.LoadCustomers | dashboard.LoadResellers
		case "databases":
			sections |= dashboard.LoadDatabases | dashboard.LoadServices
		case "dns", "ssl", "backups", "api":
		default:
			sections |= dashboard.LoadServices
		}
	case "site-files", "site-file-edit":
		sections = dashboard.LoadSites | dashboard.LoadSubscriptions | dashboard.LoadPhase6
	case "activity", "account-2fa", "tools-settings":
		sections = 0
	case "subscriptions":
		sections = dashboard.LoadSubscriptions | dashboard.LoadPlansAndSettings | dashboard.LoadCustomers | dashboard.LoadCapabilities
	case "subscription-new":
		sections = dashboard.LoadCustomers | dashboard.LoadPlansAndSettings | dashboard.LoadCapabilities | dashboard.LoadSubscriptions
	case "subscription-detail":
		sections = dashboard.LoadSubscriptions | dashboard.LoadSites | dashboard.LoadServices | dashboard.LoadUsage | dashboard.LoadCapabilities
		if tab == "" {
			tab = "overview"
		}
		switch tab {
		case "overview":
			sections |= dashboard.LoadDatabases | dashboard.LoadPhase6
		case "resources":
			sections |= dashboard.LoadPlansAndSettings | dashboard.LoadAddonPlans
		case "backups":
			sections |= dashboard.LoadPhase6
		case "activity":
			sections |= dashboard.LoadAudit
		}
	case "customers":
		sections = dashboard.LoadCustomers | dashboard.LoadResellers | dashboard.LoadSubscriptions | dashboard.LoadSites | dashboard.LoadDatabases
	case "customer-detail":
		sections = dashboard.LoadCustomers | dashboard.LoadResellers | dashboard.LoadSubscriptions | dashboard.LoadSites | dashboard.LoadDatabases |
			dashboard.LoadPlansAndSettings | dashboard.LoadCapabilities
	case "resellers":
		sections = dashboard.LoadResellers | dashboard.LoadResellerPlans | dashboard.LoadCustomers | dashboard.LoadSubscriptions
	case "service-plans", "plan-detail":
		sections = dashboard.LoadPlansAndSettings | dashboard.LoadAddonPlans | dashboard.LoadResellerPlans |
			dashboard.LoadResellers | dashboard.LoadSubscriptions | dashboard.LoadCapabilities | dashboard.LoadPlanRevisions
	case "reseller-plans", "reseller-plan-detail", "reseller-plan-new", "plan-new", "addon-detail", "addon-new", "my-resources":
		sections = dashboard.LoadAll
	case "mail":
		sections = dashboard.LoadSubscriptions | dashboard.LoadSites | dashboard.LoadUsage |
			dashboard.LoadServices | dashboard.LoadPhase6 | dashboard.LoadCustomers | dashboard.LoadResellers
	case "backups":
		sections = dashboard.LoadPhase6 | dashboard.LoadSites | dashboard.LoadSubscriptions
	case "certificates":
		sections = dashboard.LoadSites | dashboard.LoadSubscriptions
	default:
		sections = dashboard.LoadAll
	}
	if supportID > 0 {
		sections |= dashboard.LoadCustomers
	}
	if includeShell {
		// The sidebar reports website problems on every page, so it needs them.
		sections |= dashboard.LoadSubscriptions | dashboard.LoadCapabilities | dashboard.LoadSites
	}
	return sections
}

func workspaceRouteAllowed(role auth.Role, route string) bool {
	clientRoutes := map[string]bool{"dashboard": true, "sites": true, "site-new": true, "site-detail": true, "site-files": true, "site-file-edit": true, "subscriptions": true, "databases": true, "backups": true, "certificates": true, "mail": true, "activity": true, "subscription-detail": true, "account-2fa": true}
	if role == auth.RoleAdmin {
		return true
	}
	if role == auth.RoleClient {
		return clientRoutes[route]
	}
	if role == auth.RoleReseller {
		return map[string]bool{"dashboard": true, "sites": true, "site-new": true, "site-detail": true, "site-files": true, "site-file-edit": true, "databases": true, "backups": true, "certificates": true, "mail": true, "activity": true, "customers": true, "customer-detail": true, "subscriptions": true, "subscription-detail": true, "subscription-new": true, "service-plans": true, "plan-detail": true, "plan-new": true, "addon-detail": true, "addon-new": true, "my-resources": true, "account-2fa": true}[route]
	}
	return false
}

func parseQueryInt64(r *http.Request, name string) int64 {
	value, _ := strconv.ParseInt(strings.TrimSpace(r.URL.Query().Get(name)), 10, 64)
	if value < 0 {
		return 0
	}
	return value
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r, func() {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
	})
	if !ok {
		return
	}
	if s.workspace == nil {
		writeSPAJSON(w, http.StatusOK, map[string]any{"ok": true, "results": []types.SearchResult{}})
		return
	}
	supportID := int64(0)
	if user.Role == auth.RoleAdmin && r.URL.Query().Has("support_customer_id") {
		supportID = parseQueryInt64(r, "support_customer_id")
		if supportID <= 0 {
			writeSPAError(w, http.StatusBadRequest, "Invalid support customer.")
			return
		}
	}
	results, err := s.workspace.Search(r.Context(), user, r.URL.Query().Get("q"), 5, supportID)
	if err != nil {
		writeSPAError(w, http.StatusInternalServerError, "Search unavailable")
		return
	}
	if supportID > 0 {
		prefix := "/support/customers/" + strconv.FormatInt(supportID, 10)
		for i := range results {
			results[i].URL = prefix + results[i].URL
		}
	} else if user.Role == auth.RoleAdmin {
		results = append(results, web.SearchSettings(r.URL.Query().Get("q"), s.dashboardActions(user), 5)...)
	}
	writeSPAJSON(w, http.StatusOK, map[string]any{"ok": true, "results": results})
}

func normalizeOnboardingDomain(raw string) string {
	domain := strings.ToLower(strings.TrimSpace(raw))
	domain = strings.TrimPrefix(domain, "https://")
	domain = strings.TrimPrefix(domain, "http://")
	if idx := strings.IndexAny(domain, "/?#"); idx >= 0 {
		domain = domain[:idx]
	}
	domain = strings.TrimRight(domain, ".")
	return strings.TrimSpace(domain)
}

func validOnboardingEmail(email string) bool {
	address, err := mail.ParseAddress(email)
	return err == nil && address.Address == email
}

func validateOnboardingRequest(req types.OnboardSubscriptionReq) (string, string) {
	switch req.CustomerMode {
	case "", "existing", "new":
	default:
		return "", "Invalid customer selection"
	}
	switch {
	case req.CustomerMode != "new" && req.CustomerID <= 0:
		return "customer_id", "Choose a customer."
	case req.PlanID <= 0:
		return "plan_id", "Choose a plan."
	case req.CustomerMode == "new" && strings.TrimSpace(req.Customer.Email) == "":
		return "email", "Enter the customer's email address."
	case req.CustomerMode == "new" && !validOnboardingEmail(req.Customer.Email):
		return "email", "Enter a complete email address, such as name@example.com."
	case req.CustomerMode == "new" && (strings.ContainsAny(req.Customer.DisplayName, "\x00\r\n") || strings.ContainsAny(req.Customer.Company, "\x00\r\n")):
		return "", "Customer details contain invalid characters"
	case req.CustomerMode == "new" && req.Customer.EnableLogin && strings.TrimSpace(req.Customer.Password) == "":
		return "password", "Enter a password so this customer can sign in."
	case req.CustomerMode == "new" && req.Customer.EnableLogin && len(req.Customer.Password) < 12:
		return "password", "Use at least 12 characters."
	case req.CreateSite && req.Site.Domain == "":
		return "domain", "Enter a domain name, such as example.com."
	case req.CreateSite && site.ValidateDomain(req.Site.Domain) != nil:
		return "domain", "Enter the full domain name, such as example.com."
	case req.SubscriptionName == "":
		return "subscription_name", "Subscription name is required"
	case strings.ContainsAny(req.SubscriptionName, "\x00\r\n"):
		return "subscription_name", "Subscription name contains invalid characters"
	case utf8.RuneCountInString(req.SubscriptionName) > 120:
		return "subscription_name", "Subscription name must be 120 characters or fewer"
	default:
		return "", ""
	}
}

func (s *Server) handleOnboardSubscription(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	if s.quotas == nil {
		if wantsSPAJSON(r) {
			writeSPAError(w, http.StatusServiceUnavailable, "Subscription management is not configured")
			return
		}
		http.Error(w, "Subscription management is not configured", http.StatusServiceUnavailable)
		return
	}
	if !parseFormOrError(w, r, "Invalid onboarding form") {
		return
	}
	secureWithSSL := parseFormBool(r, "secure_with_ssl")
	req := types.OnboardSubscriptionReq{
		CustomerMode:     strings.TrimSpace(r.Form.Get("customer_mode")),
		Customer:         parseCustomerRequest(r),
		PlanID:           parseFormInt64Default(r, "plan_id", 0),
		SubscriptionName: strings.TrimSpace(r.Form.Get("subscription_name")),
		CreateSite:       parseFormBool(r, "create_site"),
		Site: types.CreateSiteReq{
			SecureWithSSL: secureWithSSL,
			Username:      strings.ToLower(strings.TrimSpace(firstNonEmpty(r.Form.Get("system_username"), r.Form.Get("username")))),
			Domain:        normalizeOnboardingDomain(r.Form.Get("domain")),
			PHPVersion:    strings.TrimSpace(r.Form.Get("php_version")),
		},
	}
	if req.SubscriptionName == "" && req.CreateSite && req.Site.Domain != "" {
		req.SubscriptionName = req.Site.Domain
	}
	subscriptionReq := types.CreateSubscriptionReq{
		PlanID:           req.PlanID,
		SubscriptionName: req.SubscriptionName,
		SystemUsername:   req.Site.Username,
		Status:           "active",
	}
	if req.CustomerMode == "new" {
		subscriptionReq.NewCustomer = &req.Customer
	} else {
		req.CustomerID = parseFormInt64Default(r, "customer_id", 0)
		subscriptionReq.CustomerID = req.CustomerID
	}
	field, msg := validateOnboardingRequest(req)
	if checker, ok := s.sites.(domainAvailabilityChecker); ok && msg == "" && req.CreateSite {
		// Check the name first: a taken domain must not leave behind a new
		// customer and subscription without the website they were created for.
		if err := checker.DomainAvailable(r.Context(), req.Site.Domain); err != nil {
			field, msg = explainFormError("Could not check the domain", err)
		}
	}
	if msg != "" {
		fieldFailure(w, r, http.StatusBadRequest, field, msg)
		return
	}
	var input websiteCreateInput
	var result web.SiteCreationResult
	if req.CreateSite {
		w.Header().Set("Cache-Control", "private, no-store")
		kind := firstNonEmpty(r.PostForm.Get("website_type"), "php")
		switch kind {
		case "php", "wordpress", "git", "laravel", "static", "node", "python":
		default:
			formFailure(w, r, "Choose a website or application for the first site.")
			return
		}
		var parseErr error
		input, parseErr = parseWebsiteOptions(r, websiteCreateInput{Kind: kind, Domain: req.Site.Domain, SecureWithSSL: secureWithSSL, IncludeWWW: parseFormBool(r, "include_www")})
		if parseErr != nil {
			formFailure(w, r, "Review your website details and administrator email.")
			return
		}
		if s.sites == nil || (kind == "wordpress" && s.wordpress == nil) {
			formFailure(w, r, "Website setup is unavailable.")
			return
		}
		r = r.WithContext(provision.WithSiteRuntimeCheck(r.Context()))
		if msg := s.websiteGate(r, user, req.PlanID, input); msg != "" {
			formFailure(w, r, msg)
			return
		}
		req.Site.PHPVersion = input.PHPVersion
		req.Site.Limits.Delivery = input.Delivery
		req.Site.IncludeWWW = input.IncludeWWW
	}
	sub, err := s.quotas.CreateSubscription(r.Context(), user, subscriptionReq)
	if err != nil {
		formError(w, r, "Could not create subscription", err)
		return
	}
	req.CustomerID = sub.CustomerID
	s.recordAudit(r.Context(), user, req.CustomerID, sub.ID, "subscription.created", "subscription", sub.ID, nil)
	notice := "subscription-saved"
	var siteID int64
	var siteErr error
	if req.CreateSite {
		req.Site.SubscriptionID = sub.ID
		input.SubscriptionID = sub.ID
		if input.Kind == "wordpress" {
			siteErr = s.wordpress.PreflightNewSite(r.Context(), user, sub.ID)
		}
		if siteErr == nil {
			siteID, siteErr = s.sites.CreateSiteFor(r.Context(), user, user.ID, req.Site)
		}
		if siteErr != nil {
			notice = "subscription-site-warning"
		} else {
			s.recordAudit(r.Context(), user, req.CustomerID, sub.ID, "site.queued", "site", siteID, map[string]any{"website_type": input.Kind, "source": input.Guide, "domain": input.Domain})
			result, _ = s.finishWebsite(r, user, siteID, input)
		}
	}
	if sub.Warning != "" && notice == "subscription-saved" {
		notice = "subscription-warning"
	}
	if wantsSPAJSON(r) {
		if req.CreateSite && siteErr != nil {
			warning := websiteCreateMessage(siteErr)
			writeSPAJSON(w, http.StatusCreated, map[string]any{
				"ok":              true,
				"partial":         true,
				"subscription_id": sub.ID,
				"redirect":        "/subscriptions/" + strconv.FormatInt(sub.ID, 10) + "?notice=subscription-site-warning",
				"warning":         warning,
				"notice":          "Subscription created, but the website could not be started: " + warning,
			})
			return
		}
		if req.CreateSite && siteID > 0 {
			payload := map[string]any{
				"ok":              true,
				"subscription_id": sub.ID,
				"site_id":         siteID,
				"redirect":        result.SetupURL, "website_type": input.Kind,
				"admin_password": result.AdminPassword, "admin_user": result.AdminUser, "partial": result.Partial,
				"subscription_url": "/subscriptions/" + strconv.FormatInt(sub.ID, 10),
				"notice":           "Subscription created and website setup started.",
			}
			if sub.Warning != "" {
				payload["warning"] = sub.Warning
				payload["notice"] = "Subscription created and website setup started. " + sub.Warning
			}
			if result.Partial {
				payload["warning"] = result.Message
				payload["notice"] = result.Message
			}
			writeSPAJSON(w, http.StatusCreated, payload)
			return
		}
		payload := map[string]any{
			"ok":              true,
			"subscription_id": sub.ID,
			"redirect":        "/subscriptions/" + strconv.FormatInt(sub.ID, 10) + "?notice=" + notice,
			"notice":          "Subscription created.",
		}
		if sub.Warning != "" {
			payload["warning"] = sub.Warning
			payload["notice"] = "Subscription created. " + sub.Warning
		}
		writeSPAJSON(w, http.StatusCreated, payload)
		return
	}
	if siteID > 0 && siteErr == nil {
		if input.Kind == "wordpress" {
			s.renderWebsiteCreatePage(w, r, user, http.StatusAccepted, input, "", &result)
			return
		}
		http.Redirect(w, r, result.SetupURL, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/subscriptions/"+strconv.FormatInt(sub.ID, 10)+"?notice="+notice, http.StatusSeeOther)
}

func (s *Server) handleSubscriptionStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	if s.quotas == nil {
		http.Error(w, "Subscription management is not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid subscription status form")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	status := strings.TrimSpace(r.Form.Get("status"))
	if err = s.quotas.SetSubscriptionStatus(r.Context(), user, id, status); err != nil {
		formError(w, r, "Could not update subscription", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, id, "subscription.status_changed", "subscription", id, map[string]any{"status": status})
	http.Redirect(w, r, "/subscriptions/"+strconv.FormatInt(id, 10)+"?tab=resources&notice=subscription-status-saved", http.StatusSeeOther)
}

func (s *Server) handleClonePlan(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	if s.quotas == nil {
		http.Error(w, "Plan management is not configured", http.StatusServiceUnavailable)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid plan clone form")
		return
	}
	data, err := s.loadDashboard(r.Context(), user)
	if err != nil {
		formFailure(w, r, "Could not load plan")
		return
	}
	var source controlquota.Plan
	found := false
	for _, plan := range data.Plans {
		if plan.ID == id {
			source = plan
			found = true
			break
		}
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	originalName := source.Name
	source.ID = 0
	source.Name = strings.TrimSpace(r.Form.Get("clone_name"))
	if source.Name == "" {
		source.Name = originalName + " Copy"
	}
	source.IsActive = false
	cloned, err := s.quotas.UpsertPlan(r.Context(), user, source)
	if err != nil {
		formError(w, r, "Could not clone plan", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "plan.cloned", "plan", cloned.ID, map[string]any{"source_plan_id": id})
	http.Redirect(w, r, "/service-plans/"+strconv.FormatInt(cloned.ID, 10)+"?notice=plan-saved", http.StatusSeeOther)
}

func (s *Server) handleEnterSupport(w http.ResponseWriter, r *http.Request) {
	s.handleSupportTransition(w, r, "support.entered", true)
}
func (s *Server) handleExitSupport(w http.ResponseWriter, r *http.Request) {
	s.handleSupportTransition(w, r, "support.exited", false)
}
func (s *Server) handleSupportTransition(w http.ResponseWriter, r *http.Request, action string, enter bool) {
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	s.recordAudit(r.Context(), user, id, 0, action, "customer", id, nil)
	target := "/customers/" + strconv.FormatInt(id, 10)
	if enter {
		target = "/support/customers/" + strconv.FormatInt(id, 10) + "/dashboard"
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *Server) recordAudit(ctx context.Context, actor auth.SessionUser, customerID, subscriptionID int64, action, target string, targetID int64, metadata map[string]any) {
	if s.workspace == nil {
		return
	}
	raw, _ := json.Marshal(metadata)
	_ = s.workspace.RecordAudit(ctx, types.AuditEvent{ActorUserID: actor.ID, CustomerID: customerID, SubscriptionID: subscriptionID, Action: action, TargetType: target, TargetID: targetID, Metadata: raw})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(SessionCookieName); err == nil {
		_ = s.sessions.Delete(r.Context(), cookie.Value)
	}

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) handleCreateSite(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if user.Role != auth.RoleAdmin && user.Role != auth.RoleClient && user.Role != auth.RoleReseller {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if s.sites == nil {
		if wantsSPAJSON(r) {
			writeSPAError(w, http.StatusServiceUnavailable, "Site provisioning is not configured")
			return
		}
		http.Error(w, "Site provisioning is not configured", http.StatusServiceUnavailable)
		return
	}
	if err := parseSiteForm(r); err != nil {
		status := http.StatusBadRequest
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			status = http.StatusRequestEntityTooLarge
		}
		if wantsSPAJSON(r) {
			writeSPAError(w, status, "Invalid site form")
			return
		}
		if status == http.StatusRequestEntityTooLarge {
			http.Error(w, "Request body too large", status)
			return
		}
		formFailure(w, r, "Invalid site form")
		return
	}

	req := types.CreateSiteReq{
		SecureWithSSL:  r.Form.Get("secure_with_ssl") == "true",
		SubscriptionID: parseFormInt64Default(r, "subscription_id", 0),
		Username:       strings.ToLower(strings.TrimSpace(r.Form.Get("username"))),
		Domain:         strings.ToLower(strings.TrimSpace(r.Form.Get("domain"))),
		PHPVersion:     strings.TrimSpace(r.Form.Get("php_version")),
	}
	if wantsSPAJSON(r) && req.SubscriptionID <= 0 {
		writeSPAError(w, http.StatusBadRequest, "Select an active subscription.")
		return
	}
	if (user.Role == auth.RoleClient || user.Role == auth.RoleReseller) && req.SubscriptionID <= 0 {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	resourceOwnerID, err := parseOptionalOwnerID(r, user.ID)
	if err != nil {
		if wantsSPAJSON(r) {
			writeSPAFormError(w, "Invalid site form", err)
			return
		}
		formError(w, r, "Invalid site form", err)
		return
	}
	siteID, err := s.sites.CreateSiteFor(r.Context(), user, resourceOwnerID, req)
	if err != nil {
		if refusedAccess(err) {
			http.NotFound(w, r)
			return
		}
		if wantsSPAJSON(r) {
			writeSPAFormError(w, "Could not create site", err)
			return
		}
		formError(w, r, "Could not create site", err)
		return
	}
	customerID := int64(0)
	if s.workspace != nil {
		customerID, _ = s.workspace.CustomerIDForSubscription(r.Context(), req.SubscriptionID)
	}
	s.recordAudit(r.Context(), user, customerID, req.SubscriptionID, "site.queued", "site", siteID, map[string]any{"domain": req.Domain})
	progress := supportRedirectPath(r, user, fmt.Sprintf("/sites/%d/setup", siteID))
	if wantsSPAJSON(r) {
		writeSPAJSON(w, http.StatusAccepted, map[string]any{
			"ok":        true,
			"site_id":   siteID,
			"redirect":  supportRedirectPath(r, user, fmt.Sprintf("/sites/%d?tab=overview", siteID)),
			"setup_url": progress, "status_url": progress + "/status", "kind": "website", "domain": req.Domain, "ssl_requested": req.SecureWithSSL,
			"notice": "Website setup started.",
		})
		return
	}
	http.Redirect(w, r, progress, http.StatusSeeOther)
}

func (s *Server) handleCreateSubdomain(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	creator, ok := s.sites.(SubdomainCreator)
	if !ok || (user.Role != auth.RoleAdmin && user.Role != auth.RoleReseller && user.Role != auth.RoleClient) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	parentID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || parentID <= 0 {
		http.NotFound(w, r)
		return
	}
	if err := parseSiteForm(r); err != nil {
		if wantsSPAJSON(r) {
			writeSPAError(w, http.StatusBadRequest, "Invalid subdomain form")
		} else {
			formFailure(w, r, "Invalid subdomain form")
		}
		return
	}
	label := strings.ToLower(strings.TrimSpace(r.Form.Get("label")))
	if strings.TrimSpace(r.Form.Get("support_customer_id")) != "" {
		data, loadErr := s.loadDashboard(r.Context(), user)
		if loadErr != nil {
			writeSPAError(w, http.StatusServiceUnavailable, "Could not verify support scope.")
			return
		}
		var parent dashboard.Site
		for _, site := range data.Sites {
			if site.ID == parentID {
				parent = site
				break
			}
		}
		if parent.ID == 0 || !databaseSupportScopeAllowed(r, user, parent.CustomerID) {
			http.NotFound(w, r)
			return
		}
	}
	var siteID int64
	if r.Form.Get("secure_with_ssl") == "true" {
		secureCreator, ok := s.sites.(interface {
			CreateSubdomainWithSSLFor(context.Context, auth.SessionUser, int64, string, string, bool) (int64, error)
		})
		if !ok {
			writeSPAError(w, http.StatusServiceUnavailable, "Secure subdomain creation is unavailable.")
			return
		}
		siteID, err = secureCreator.CreateSubdomainWithSSLFor(r.Context(), user, parentID, label, "", true)
	} else {
		siteID, err = creator.CreateSubdomainFor(r.Context(), user, parentID, label, "")
	}
	if err != nil {
		if refusedAccess(err) {
			http.NotFound(w, r)
			return
		}
		if wantsSPAJSON(r) {
			writeSPAFormError(w, "Could not create subdomain", err)
		} else {
			formError(w, r, "Could not create subdomain", err)
		}
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "site.subdomain_queued", "site", siteID, map[string]any{"parent_site_id": parentID, "label": label})
	progress := supportRedirectPath(r, user, fmt.Sprintf("/sites/%d/setup", siteID))
	redirect := supportRedirectPath(r, user, fmt.Sprintf("/sites/%d?tab=overview&notice=subdomain-created", siteID))
	if wantsSPAJSON(r) {
		writeSPAJSON(w, http.StatusAccepted, map[string]any{"ok": true, "site_id": siteID, "kind": "subdomain", "ssl_requested": r.Form.Get("secure_with_ssl") == "true", "redirect": redirect, "setup_url": progress, "status_url": progress + "/status", "notice": "Creating subdomain."})
		return
	}
	http.Redirect(w, r, progress, http.StatusSeeOther)
}

func (s *Server) handleCreateDatabase(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if user.Role != auth.RoleAdmin && user.Role != auth.RoleClient && user.Role != auth.RoleReseller {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if s.databases == nil {
		http.Error(w, "Database provisioning is not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid database form")
		return
	}

	engine := strings.ToLower(strings.TrimSpace(r.Form.Get("engine")))
	if engine == "" {
		engine = string(types.EngineMariaDB)
	}
	req := types.CreateDatabaseReq{
		SubscriptionID: parseFormInt64Default(r, "subscription_id", 0),
		SiteID:         parseFormInt64Default(r, "site_id", 0),
		Engine:         types.DBEngine(engine),
		DBName:         strings.ToLower(strings.TrimSpace(r.Form.Get("db_name"))),
		DBUser:         strings.ToLower(strings.TrimSpace(r.Form.Get("db_user"))),
		Password:       r.Form.Get("password"),
	}
	if err := s.prepareDatabaseCreate(r, user, &req); err != nil {
		if refusedAccess(err) {
			http.NotFound(w, r)
			return
		}
		writeSPAError(w, http.StatusBadRequest, "Could not validate database ownership.")
		return
	}
	if (user.Role == auth.RoleClient || user.Role == auth.RoleReseller) && req.SubscriptionID <= 0 {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	resourceOwnerID, err := parseOptionalOwnerID(r, user.ID)
	if err != nil {
		formError(w, r, "Invalid database form", err)
		return
	}
	if err = prepareDatabaseIdempotency(r, user, resourceOwnerID, &req); err != nil {
		writeSPAError(w, http.StatusBadRequest, "Invalid database request key.")
		return
	}
	var databaseID int64
	if creator, ok := s.databases.(databaseIdempotentCreator); ok {
		databaseID, err = creator.CreateDatabaseIdempotentFor(r.Context(), user, resourceOwnerID, req)
	} else {
		databaseID, err = s.databases.CreateDatabaseFor(r.Context(), user, resourceOwnerID, req)
	}
	if err != nil {
		if errors.Is(err, provision.ErrDatabaseIdempotencyConflict) || errors.Is(err, provision.ErrDatabaseExists) {
			if wantsSPAJSON(r) {
				writeSPAJSON(w, http.StatusConflict, map[string]any{"ok": false, "error": databaseNameTaken, "field": "db_name"})
				return
			}
			fieldFailure(w, r, http.StatusConflict, "db_name", databaseNameTaken)
			return
		}
		if refusedAccess(err) {
			http.NotFound(w, r)
			return
		}
		field, message := explainFormError("Could not create database", err)
		if field == "" && !errors.Is(err, controlquota.ErrExceeded) {
			log.Printf("create database for subscription %d: %v", req.SubscriptionID, err)
			message = "Could not create database. Nothing was saved. Check the name, user and password, then try again."
		}
		if wantsSPAJSON(r) {
			writeSPAJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": message, "field": field})
			return
		}
		fieldFailure(w, r, http.StatusBadRequest, field, message)
		return
	}
	customerID := int64(0)
	if s.workspace != nil {
		customerID, _ = s.workspace.CustomerIDForSubscription(r.Context(), req.SubscriptionID)
	}
	s.recordAudit(r.Context(), user, customerID, req.SubscriptionID, "database.queued", "database", databaseID, map[string]any{"name": req.DBName})
	if wantsSPAJSON(r) {
		statusURL := ""
		if req.SiteID > 0 {
			statusURL = "/sites/" + strconv.FormatInt(req.SiteID, 10) + "/databases/status"
			if supportID := parseFormInt64Default(r, "support_customer_id", 0); user.Role == auth.RoleAdmin && supportID > 0 {
				statusURL += "?support_customer_id=" + strconv.FormatInt(supportID, 10)
			}
		}
		writeSPAJSON(w, http.StatusAccepted, map[string]any{"ok": true, "database_id": databaseID, "status_url": statusURL, "notice": "Creating the database now."})
		return
	}
	if req.SiteID > 0 {
		http.Redirect(w, r, supportRedirectPath(r, user, "/sites/"+strconv.FormatInt(req.SiteID, 10)+"?tab=databases&notice=database-queued"), http.StatusSeeOther)
		return
	}
	redirectAfterPost(w, r, "/databases?notice=database-queued")
}

func (s *Server) handleIssueCertificate(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if user.Role != auth.RoleAdmin && user.Role != auth.RoleClient && user.Role != auth.RoleReseller {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if s.certificates == nil {
		http.Error(w, "Certificate provisioning is not configured", http.StatusServiceUnavailable)
		return
	}
	if user.Role != auth.RoleAdmin && s.workspace == nil {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid certificate form")
		return
	}

	issuer := types.CertIssuer(strings.TrimSpace(r.Form.Get("issuer")))
	if issuer != types.CertIssuerACME && issuer != types.CertIssuerLocalSelfSigned {
		formFailure(w, r, "Choose a certificate issuer")
		return
	}
	domain := strings.TrimSpace(r.Form.Get("domain"))
	certificateID, err := s.certificates.IssueCertificate(r.Context(), user, domain, issuer)
	if err != nil {
		if errors.Is(err, provision.ErrForbidden) {
			http.NotFound(w, r)
			return
		}
		formError(w, r, "Could not issue certificate", err)
		return
	}
	customerID := int64(0)
	if s.workspace != nil {
		customerID, _ = s.workspace.CustomerIDForDomain(r.Context(), domain)
	}
	s.recordAudit(r.Context(), user, customerID, 0, "certificate.queued", "site", certificateID, map[string]any{"domain": domain, "issuer": issuer})
	if siteID := parseFormInt64Default(r, "site_id", 0); siteID > 0 {
		http.Redirect(w, r, supportRedirectPath(r, user, "/sites/"+strconv.FormatInt(siteID, 10)+"?tab=ssl&notice=certificate-queued"), http.StatusSeeOther)
		return
	}
	redirectAfterPost(w, r, "/certificates?notice=certificate-queued")
}

func (s *Server) handleInstallCustomCertificate(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if user.Role != auth.RoleAdmin && user.Role != auth.RoleClient && user.Role != auth.RoleReseller {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if s.customCertificates == nil {
		http.Error(w, "Custom certificate installation is not configured", http.StatusServiceUnavailable)
		return
	}
	siteID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || siteID <= 0 {
		http.NotFound(w, r)
		return
	}
	if err = r.ParseMultipartForm(certificates.MaxBundleBytes); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "Certificate request is too large", http.StatusRequestEntityTooLarge)
			return
		}
		formFailure(w, r, "Invalid custom certificate form")
		return
	}
	if r.MultipartForm != nil {
		defer r.MultipartForm.RemoveAll()
	}
	certificatePEM, err := readCertificateUpload(r, "certificate", true)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	privateKeyPEM, err := readCertificateUpload(r, "private_key", true)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	chainPEM, err := readCertificateUpload(r, "chain", false)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	jobID, err := s.customCertificates.InstallCustomCertificate(r.Context(), user, siteID, certificates.Bundle{
		CertificatePEM: certificatePEM, PrivateKeyPEM: privateKeyPEM, ChainPEM: chainPEM,
	})
	if err != nil {
		if errors.Is(err, provision.ErrForbidden) || errors.Is(err, sql.ErrNoRows) {
			http.NotFound(w, r)
			return
		}
		formError(w, r, "Could not install custom certificate", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "certificate.custom_queued", "site", siteID, map[string]any{"job_id": jobID})
	http.Redirect(w, r, supportRedirectPath(r, user, "/sites/"+strconv.FormatInt(siteID, 10)+"?tab=ssl&notice=certificate-queued"), http.StatusSeeOther)
}

func readCertificateUpload(r *http.Request, name string, required bool) ([]byte, error) {
	file, header, err := r.FormFile(name)
	if err != nil {
		if !required && errors.Is(err, http.ErrMissingFile) {
			return nil, nil
		}
		return nil, fmt.Errorf("%s file is required", strings.ReplaceAll(name, "_", " "))
	}
	defer file.Close()
	if header.Size > certificates.MaxPEMBytes {
		return nil, fmt.Errorf("%s file must be 256 KB or smaller", strings.ReplaceAll(name, "_", " "))
	}
	data, err := io.ReadAll(io.LimitReader(file, certificates.MaxPEMBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read %s file: %w", strings.ReplaceAll(name, "_", " "), err)
	}
	if len(data) > certificates.MaxPEMBytes {
		return nil, fmt.Errorf("%s file must be 256 KB or smaller", strings.ReplaceAll(name, "_", " "))
	}
	return data, nil
}

func (s *Server) handleCreateBackup(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if user.Role != auth.RoleAdmin && user.Role != auth.RoleClient && user.Role != auth.RoleReseller {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if s.phase6 == nil {
		http.Error(w, "Phase 6 operations are not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid backup form")
		return
	}
	req := types.CreateBackupReq{
		SubscriptionID: parseFormInt64Default(r, "subscription_id", 0),
		Domain:         strings.TrimSpace(r.Form.Get("domain")),
	}
	if (user.Role == auth.RoleClient || user.Role == auth.RoleReseller) && req.SubscriptionID <= 0 {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	resourceOwnerID, err := parseOptionalOwnerID(r, user.ID)
	if err != nil {
		formError(w, r, "Invalid backup form", err)
		return
	}
	backupID, err := s.phase6.CreateBackupFor(r.Context(), user, resourceOwnerID, req)
	if err != nil {
		if errors.Is(err, provision.ErrForbidden) {
			http.NotFound(w, r)
			return
		}
		formError(w, r, "Could not create backup", err)
		return
	}
	customerID := int64(0)
	if s.workspace != nil {
		customerID, _ = s.workspace.CustomerIDForSubscription(r.Context(), req.SubscriptionID)
	}
	s.recordAudit(r.Context(), user, customerID, req.SubscriptionID, "backup.queued", "backup", backupID, map[string]any{"domain": req.Domain})
	if r.Form.Get("return_to") == "subscription-backups" && req.SubscriptionID > 0 {
		path := supportRedirectPath(r, user, "/subscriptions/"+strconv.FormatInt(req.SubscriptionID, 10)+"?tab=backups&notice=backup-queued")
		if wantsSPAJSON(r) {
			writeSPAJSON(w, 202, map[string]any{"ok": true, "backup_id": backupID, "redirect": path})
		} else {
			http.Redirect(w, r, path, 303)
		}
		return
	}
	if siteID := parseFormInt64Default(r, "site_id", 0); siteID > 0 {
		http.Redirect(w, r, supportRedirectPath(r, user, "/sites/"+strconv.FormatInt(siteID, 10)+"?tab=backups&notice=backup-queued"), http.StatusSeeOther)
		return
	}
	redirectAfterPost(w, r, "/backups?notice=backup-queued")
}

func (s *Server) handleRestoreBackup(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if user.Role != auth.RoleAdmin && user.Role != auth.RoleClient && user.Role != auth.RoleReseller {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if s.phase6 == nil {
		http.Error(w, "Phase 6 operations are not configured", http.StatusServiceUnavailable)
		return
	}
	if user.Role != auth.RoleAdmin && s.workspace == nil {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid restore form")
		return
	}
	backupID, err := strconv.ParseInt(strings.TrimSpace(r.Form.Get("backup_id")), 10, 64)
	if err != nil || backupID <= 0 {
		formFailure(w, r, "Invalid backup id")
		return
	}
	if supportID := parseFormInt64Default(r, "support_customer_id", 0); supportID > 0 {
		if user.Role != auth.RoleAdmin || s.workspace == nil {
			http.NotFound(w, r)
			return
		}
		customer, e := s.workspace.CustomerIDForBackup(r.Context(), backupID)
		if e != nil || customer != supportID {
			http.NotFound(w, r)
			return
		}
	}
	request := types.RestoreRequest{BackupID: backupID, TargetSiteID: parseFormInt64Default(r, "target_site_id", 0), BackUpFirst: r.Form.Get("backup_first") == "true"}
	restoreID, err := s.phase6.RestoreBackup(r.Context(), user, request)
	if err != nil {
		if errors.Is(err, provision.ErrForbidden) {
			http.NotFound(w, r)
			return
		}
		formError(w, r, "Could not restore backup", err)
		return
	}
	customerID := int64(0)
	if s.workspace != nil {
		customerID, _ = s.workspace.CustomerIDForBackup(r.Context(), backupID)
	}
	s.recordAudit(r.Context(), user, customerID, 0, "restore.queued", "restore", restoreID, map[string]any{"backup_id": backupID, "backup_first": request.BackUpFirst})
	if r.Form.Get("return_to") == "subscription-backups" {
		if store, ok := s.workspace.(interface {
			SubscriptionIDForBackup(context.Context, int64) (int64, error)
		}); ok {
			if subscriptionID, e := store.SubscriptionIDForBackup(r.Context(), backupID); e == nil && subscriptionID > 0 {
				path := supportRedirectPath(r, user, "/subscriptions/"+strconv.FormatInt(subscriptionID, 10)+"?tab=backups&notice=restore-queued")
				if wantsSPAJSON(r) {
					writeSPAJSON(w, 202, map[string]any{"ok": true, "restore_id": restoreID, "redirect": path})
				} else {
					http.Redirect(w, r, path, 303)
				}
				return
			}
		}
	}
	if siteID := parseFormInt64Default(r, "site_id", 0); siteID > 0 {
		http.Redirect(w, r, supportRedirectPath(r, user, "/sites/"+strconv.FormatInt(siteID, 10)+"?tab=backups&notice=restore-queued"), http.StatusSeeOther)
		return
	}
	redirectAfterPost(w, r, "/backups?notice=restore-queued")
}

func (s *Server) handleConfigureWebmail(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if s.phase6 == nil {
		http.Error(w, "Phase 6 operations are not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid webmail form")
		return
	}
	domain := strings.TrimSpace(r.Form.Get("domain"))
	jobID, err := s.phase6.ConfigureWebmail(r.Context(), user, domain)
	if err != nil {
		formError(w, r, "Could not configure webmail", err)
		return
	}
	subscriptionID := parseFormInt64Default(r, "subscription_id", 0)
	customerID := int64(0)
	if s.workspace != nil {
		customerID, _ = s.workspace.CustomerIDForDomain(r.Context(), domain)
	}
	s.recordAudit(r.Context(), user, customerID, subscriptionID, "webmail.configure_queued", "webmail_host", jobID, map[string]any{"domain": domain})
	if r.Form.Get("return_to") == "site-mail" {
		s.redirectSiteMail(w, r, user, parseFormInt64Default(r, "site_id", 0), subscriptionID, domain, "webmail-queued")
		return
	}
	target := "/mail?notice=webmail-queued"
	if subscriptionID > 0 {
		target += "&subscription_id=" + strconv.FormatInt(subscriptionID, 10)
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func (s *Server) handleConfigureDNS(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if user.Role != auth.RoleAdmin && user.Role != auth.RoleClient && user.Role != auth.RoleReseller {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if s.phase6 == nil {
		http.Error(w, "Phase 6 operations are not configured", http.StatusServiceUnavailable)
		return
	}
	if user.Role != auth.RoleAdmin && s.workspace == nil {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid dns form")
		return
	}
	domain := strings.TrimSpace(r.Form.Get("domain"))
	address := strings.TrimSpace(r.Form.Get("address"))
	zoneID, err := s.phase6.ConfigureDNS(r.Context(), user, domain, address)
	if err != nil {
		if errors.Is(err, provision.ErrForbidden) {
			http.NotFound(w, r)
			return
		}
		formError(w, r, "Could not configure dns", err)
		return
	}
	customerID := int64(0)
	if s.workspace != nil {
		customerID, _ = s.workspace.CustomerIDForDomain(r.Context(), domain)
	}
	s.recordAudit(r.Context(), user, customerID, 0, "dns.queued", "dns_zone", zoneID, map[string]any{"domain": domain, "address": address})
	if siteID := parseFormInt64Default(r, "site_id", 0); siteID > 0 {
		http.Redirect(w, r, supportRedirectPath(r, user, "/sites/"+strconv.FormatInt(siteID, 10)+"?tab=dns&notice=dns-queued"), http.StatusSeeOther)
		return
	}
	redirectAfterPost(w, r, "/sites?notice=dns-queued")
}

func (s *Server) handleReconcileSystem(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.phase6 == nil {
		http.Error(w, "Phase 6 operations are not configured", http.StatusServiceUnavailable)
		return
	}
	if _, err := s.phase6.ReconcileSystem(r.Context(), user); err != nil {
		formError(w, r, "Could not refresh the server configuration", err)
		return
	}
	http.Redirect(w, r, "/tools-settings?notice=reconcile-queued", http.StatusSeeOther)
}

func (s *Server) handleAdminer(w http.ResponseWriter, r *http.Request) {
	_, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, "/databases?notice=database-select", http.StatusSeeOther)
}

func (s *Server) handleUpsertQuota(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.quotas == nil {
		http.Error(w, "Quota management is not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid quota form")
		return
	}
	limits, err := parseQuotaLimits(r)
	if err != nil {
		formError(w, r, "Invalid quota form", err)
		return
	}
	if err := s.quotas.UpsertAccountQuota(r.Context(), user, limits); err != nil {
		formError(w, r, "Could not save quota", err)
		return
	}
	http.Redirect(w, r, "/customers?notice=quota-saved", http.StatusSeeOther)
}

func (s *Server) handleUpsertPlan(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	if s.quotas == nil {
		http.Error(w, "Plan management is not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid plan form")
		return
	}
	plan, err := parsePlan(r)
	if err != nil {
		formError(w, r, "Invalid plan form", err)
		return
	}
	saved, err := s.quotas.UpsertPlan(r.Context(), user, plan)
	if err != nil {
		formError(w, r, "Could not save plan", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "plan.saved", "plan", saved.ID, nil)
	redirectAfterPost(w, r, "/service-plans/"+strconv.FormatInt(saved.ID, 10)+"?notice=plan-saved")
}

type planPreviewer interface {
	PreviewPlan(ctx context.Context, owner auth.SessionUser, plan controlquota.Plan) (types.PlanPreview, error)
}

type planLifecycleSetter interface {
	SetPlanLifecycle(context.Context, auth.SessionUser, int64, types.PlanLifecycleStatus) error
}

func (s *Server) handlePreviewPlan(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	previewer, ok := s.quotas.(planPreviewer)
	if !ok {
		writeSPAError(w, http.StatusServiceUnavailable, "Plan preview is not configured")
		return
	}
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	var err error
	if mediaType == "multipart/form-data" {
		err = r.ParseMultipartForm(32 << 10)
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
	} else {
		err = r.ParseForm()
	}
	if err != nil {
		writeSPAError(w, http.StatusBadRequest, "Invalid plan form")
		return
	}
	plan, err := parsePlan(r)
	if err != nil {
		writeSPAError(w, http.StatusBadRequest, err.Error())
		return
	}
	preview, err := previewer.PreviewPlan(r.Context(), user, plan)
	if err != nil {
		writeSPAError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeSPAJSON(w, http.StatusOK, map[string]any{"ok": true, "preview": preview})
}

func (s *Server) handleSetPlanStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	if s.quotas == nil {
		http.Error(w, "Plan management is not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid plan status form")
		return
	}
	planID, err := parseFormInt64(r, "plan_id")
	if err != nil {
		formError(w, r, "Invalid plan status form", err)
		return
	}
	lifecycle := types.PlanLifecycleStatus(strings.TrimSpace(r.Form.Get("lifecycle_status")))
	if lifecycle == "" {
		if strings.TrimSpace(r.Form.Get("is_active")) == "true" {
			lifecycle = types.PlanLifecycleActive
		} else {
			lifecycle = types.PlanLifecycleRetired
		}
	}
	switch lifecycle {
	case types.PlanLifecycleDraft, types.PlanLifecycleActive, types.PlanLifecycleRetired:
	default:
		http.Error(w, "Invalid plan status form: unsupported lifecycle", http.StatusBadRequest)
		return
	}
	var updateErr error
	if setter, supported := s.quotas.(planLifecycleSetter); supported {
		updateErr = setter.SetPlanLifecycle(r.Context(), user, planID, lifecycle)
	} else {
		updateErr = s.quotas.SetPlanActive(r.Context(), user, planID, lifecycle == types.PlanLifecycleActive)
	}
	if updateErr != nil {
		formError(w, r, "Could not update plan status", updateErr)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "plan.status_changed", "plan", planID, map[string]any{"lifecycle_status": lifecycle})
	redirectAfterPost(w, r, "/service-plans/"+strconv.FormatInt(planID, 10)+"?notice=plan-status-saved")
}

func (s *Server) handleBulkPlanStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	if s.quotas == nil {
		http.Error(w, "Plan management is not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid plan status form")
		return
	}
	lifecycle := types.PlanLifecycleStatus(strings.TrimSpace(r.Form.Get("lifecycle_status")))
	if lifecycle == "" {
		if parseFormBool(r, "is_active") {
			lifecycle = types.PlanLifecycleActive
		} else {
			lifecycle = types.PlanLifecycleRetired
		}
	}
	if lifecycle != types.PlanLifecycleActive && lifecycle != types.PlanLifecycleRetired {
		http.Error(w, "Bulk plan status must be active or retired", http.StatusBadRequest)
		return
	}
	active := lifecycle == types.PlanLifecycleActive
	ids, err := parseFormInt64List(r, "plan_id")
	if err != nil || len(ids) == 0 {
		http.Error(w, "Select at least one plan", http.StatusBadRequest)
		return
	}
	if err := s.quotas.SetPlanStatuses(r.Context(), user, ids, active); err != nil {
		formError(w, r, "Could not update plans", err)
		return
	}
	for _, id := range ids {
		s.recordAudit(r.Context(), user, 0, 0, "plan.status_changed", "plan", id, map[string]any{"lifecycle_status": lifecycle, "bulk": true})
	}
	http.Redirect(w, r, "/service-plans?type=hosting&notice=plan-status-saved", http.StatusSeeOther)
}

func (s *Server) handleBulkAddonPlanStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid add-on status form")
		return
	}
	ids, err := parseFormInt64List(r, "addon_id")
	if err != nil || len(ids) == 0 {
		http.Error(w, "Select at least one add-on", http.StatusBadRequest)
		return
	}
	active := parseFormBool(r, "is_active")
	if err := s.quotas.SetAddonPlanStatuses(r.Context(), user, ids, active); err != nil {
		formError(w, r, "Could not update add-ons", err)
		return
	}
	for _, id := range ids {
		s.recordAudit(r.Context(), user, 0, 0, "addon.status_changed", "addon", id, map[string]any{"active": active, "bulk": true})
	}
	http.Redirect(w, r, "/service-plans?type=addon&notice=plan-status-saved", http.StatusSeeOther)
}

func (s *Server) handleBulkResellerPlanStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid reseller plan status form")
		return
	}
	ids, err := parseFormInt64List(r, "reseller_plan_id")
	if err != nil || len(ids) == 0 {
		http.Error(w, "Select at least one reseller plan", http.StatusBadRequest)
		return
	}
	active := parseFormBool(r, "is_active")
	if err := s.quotas.SetResellerPlanStatuses(r.Context(), user, ids, active); err != nil {
		formError(w, r, "Could not update reseller plans", err)
		return
	}
	for _, id := range ids {
		s.recordAudit(r.Context(), user, 0, 0, "reseller_plan.status_changed", "reseller_plan", id, map[string]any{"active": active, "bulk": true})
	}
	http.Redirect(w, r, "/service-plans?type=reseller&notice=plan-status-saved", http.StatusSeeOther)
}

func (s *Server) handleAssignSubscription(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	if s.quotas == nil {
		http.Error(w, "Subscription management is not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid subscription form")
		return
	}
	if strings.TrimSpace(r.Form.Get("customer_id")) != "" || strings.TrimSpace(r.Form.Get("customer_mode")) == "new" || strings.TrimSpace(r.Form.Get("subscription_name")) != "" {
		req, err := s.parseCreateSubscriptionRequest(r, user)
		if err != nil {
			formError(w, r, "Invalid subscription form", err)
			return
		}
		subscription, err := s.quotas.CreateSubscription(r.Context(), user, req)
		if err != nil {
			formError(w, r, "Could not save subscription", err)
			return
		}
		s.recordAudit(r.Context(), user, subscription.CustomerID, subscription.ID, "subscription.saved", "subscription", subscription.ID, nil)
		if subscription.Warning != "" {
			redirectAfterPost(w, r, "/subscriptions/"+strconv.FormatInt(subscription.ID, 10)+"?notice=subscription-warning")
			return
		}
		redirectAfterPost(w, r, "/subscriptions/"+strconv.FormatInt(subscription.ID, 10)+"?notice=subscription-saved")
		return
	}
	customerUserID, err := parseFormInt64(r, "customer_user_id")
	if err != nil {
		formError(w, r, "Invalid subscription form", err)
		return
	}
	planID, err := parseFormInt64(r, "plan_id")
	if err != nil {
		formError(w, r, "Invalid subscription form", err)
		return
	}
	assignment, err := s.quotas.AssignSubscription(r.Context(), user, customerUserID, planID)
	if err != nil {
		formError(w, r, "Could not assign subscription", err)
		return
	}
	if assignment.Warning != "" {
		http.Redirect(w, r, "/subscriptions?notice=subscription-warning", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/subscriptions?notice=subscription-saved", http.StatusSeeOther)
}

func (s *Server) handleCreateCustomer(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	if s.quotas == nil {
		http.Error(w, "Customer management is not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid customer form")
		return
	}
	req := parseCustomerRequest(r)
	customer, err := s.quotas.CreateCustomer(r.Context(), user, req)
	if err != nil {
		formError(w, r, "Could not create customer", err)
		return
	}
	s.recordAudit(r.Context(), user, customer.ID, 0, "customer.created", "customer", customer.ID, nil)
	redirectAfterPost(w, r, "/customers/"+strconv.FormatInt(customer.ID, 10)+"?notice=customer-saved")
}

func (s *Server) handleEnableCustomerLogin(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	if s.quotas == nil {
		http.Error(w, "Customer management is not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid customer login form")
		return
	}
	customerID, err := parseFormInt64(r, "customer_id")
	if err != nil {
		formError(w, r, "Invalid customer login form", err)
		return
	}
	if _, err := s.quotas.EnableCustomerLogin(r.Context(), user, customerID, strings.TrimSpace(r.Form.Get("email")), r.Form.Get("password")); err != nil {
		formError(w, r, "Could not enable customer login", err)
		return
	}
	s.recordAudit(r.Context(), user, customerID, 0, "customer.login_enabled", "customer", customerID, nil)
	redirectAfterPost(w, r, "/customers/"+strconv.FormatInt(customerID, 10)+"?notice=customer-login-saved")
}

func (s *Server) handleSetCustomerStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	if s.quotas == nil {
		http.Error(w, "Customer management is not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid customer status form")
		return
	}
	customerID, err := parseFormInt64(r, "customer_id")
	if err != nil {
		formError(w, r, "Invalid customer status form", err)
		return
	}
	status := strings.TrimSpace(r.Form.Get("status"))
	if err := s.quotas.SetCustomerStatus(r.Context(), user, customerID, status); err != nil {
		formError(w, r, "Could not update customer status", err)
		return
	}
	s.recordAudit(r.Context(), user, customerID, 0, "customer.status_changed", "customer", customerID, map[string]any{"status": status})
	redirectAfterPost(w, r, "/customers/"+strconv.FormatInt(customerID, 10)+"?notice=customer-status-saved")
}

func parseFormIDs(r *http.Request, name string) ([]int64, error) {
	values := r.Form[name]
	if len(values) == 0 {
		return nil, fmt.Errorf("select at least one item")
	}
	ids := make([]int64, 0, len(values))
	seen := make(map[int64]struct{}, len(values))
	for _, value := range values {
		id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("invalid %s", name)
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids, nil
}

func (s *Server) handleBulkCustomerStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid bulk customer action")
		return
	}
	ids, err := parseFormIDs(r, "customer_id")
	if err != nil {
		formError(w, r, "Invalid bulk customer action", err)
		return
	}
	status := strings.TrimSpace(r.Form.Get("status"))
	if err := s.quotas.SetCustomerStatuses(r.Context(), user, ids, status); err != nil {
		formError(w, r, "Could not update customers", err)
		return
	}
	for _, id := range ids {
		s.recordAudit(r.Context(), user, id, 0, "customer.status_changed", "customer", id, map[string]any{"status": status, "bulk": true})
	}
	http.Redirect(w, r, "/customers?notice=customer-status-saved", http.StatusSeeOther)
}

func (s *Server) handleBulkSubscriptionStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid bulk subscription action")
		return
	}
	ids, err := parseFormIDs(r, "subscription_id")
	if err != nil {
		formError(w, r, "Invalid bulk subscription action", err)
		return
	}
	status := strings.TrimSpace(r.Form.Get("status"))
	if err := s.quotas.SetSubscriptionStatuses(r.Context(), user, ids, status); err != nil {
		formError(w, r, "Could not update subscriptions", err)
		return
	}
	for _, id := range ids {
		s.recordAudit(r.Context(), user, 0, id, "subscription.status_changed", "subscription", id, map[string]any{"status": status, "bulk": true})
	}
	http.Redirect(w, r, "/subscriptions?notice=subscription-status-saved", http.StatusSeeOther)
}

func (s *Server) handleSubscriptionPlan(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	if s.domains == nil {
		http.Error(w, "Subscription changes are not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid subscription plan form")
		return
	}
	var ids []int64
	redirect := "/subscriptions?notice=subscription-plan-saved"
	bulk := r.PathValue("id") == ""
	if bulk {
		var err error
		ids, err = parseFormIDs(r, "subscription_id")
		if err != nil {
			formError(w, r, "Invalid subscription plan form", err)
			return
		}
	} else {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil || id <= 0 {
			http.NotFound(w, r)
			return
		}
		ids = []int64{id}
		redirect = "/subscriptions/" + strconv.FormatInt(id, 10) + "?tab=resources&notice=subscription-plan-saved"
	}
	planID, err := parseFormInt64(r, "plan_id")
	if err != nil {
		formError(w, r, "Invalid subscription plan form", err)
		return
	}
	if err = s.domains.ChangeSubscriptionPlans(r.Context(), user, ids, planID); err != nil {
		formError(w, r, "Could not change subscription plan", err)
		return
	}
	for _, id := range ids {
		s.recordAudit(r.Context(), user, 0, id, "subscription.plan_changed", "subscription", id, map[string]any{"plan_id": planID, "bulk": bulk})
	}
	http.Redirect(w, r, redirect, http.StatusSeeOther)
}

func (s *Server) handleBulkSubscriptionSubscriber(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	if s.domains == nil {
		http.Error(w, "Subscription changes are not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid subscriber form")
		return
	}
	ids, err := parseFormIDs(r, "subscription_id")
	if err != nil {
		formError(w, r, "Invalid subscriber form", err)
		return
	}
	customerID, err := parseFormInt64(r, "customer_id")
	if err != nil {
		formError(w, r, "Invalid subscriber form", err)
		return
	}
	if err = s.domains.ChangeSubscriptionSubscriber(r.Context(), user, ids, customerID); err != nil {
		formError(w, r, "Could not change subscriber", err)
		return
	}
	for _, id := range ids {
		s.recordAudit(r.Context(), user, customerID, id, "subscription.subscriber_changed", "subscription", id, map[string]any{"customer_id": customerID, "bulk": true})
	}
	http.Redirect(w, r, "/subscriptions?notice=subscription-subscriber-saved", http.StatusSeeOther)
}

func (s *Server) handleSiteHosting(w http.ResponseWriter, r *http.Request) {
	s.handleSiteSettings(w, r, "hosting")
}

func (s *Server) handleSitePHPSettings(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if s.domains == nil {
		http.Error(w, "Domain settings are not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid PHP settings")
		return
	}
	siteID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || siteID <= 0 {
		http.NotFound(w, r)
		return
	}
	patch, err := typedSitePolicyPatch(r, true)
	if err != nil {
		formFailure(w, r, "Invalid PHP settings")
		return
	}
	req := types.UpdateSitePHPSettingsReq{
		SiteID: siteID, DesiredPHPVersion: strings.TrimSpace(r.Form.Get("desired_php_version")), PolicyPatch: patch,
	}
	if err = s.domains.UpdateSitePHPSettings(r.Context(), user, req); err != nil {
		formError(w, r, "Could not update PHP settings", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "site.php_settings_changed", "site", siteID, map[string]any{"php_version": req.DesiredPHPVersion})
	sitePolicyResult(w, r, user, "/sites/"+strconv.FormatInt(siteID, 10)+"?tab=php&notice=site-settings-saved")
}

func parseFormOrError(w http.ResponseWriter, r *http.Request, invalidMessage string) bool {
	if err := r.ParseForm(); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			if wantsSPAJSON(r) {
				writeSPAError(w, http.StatusRequestEntityTooLarge, "Request body too large")
				return false
			}
			http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
			return false
		}
		formFailure(w, r, invalidMessage)
		return false
	}
	return true
}

func (s *Server) handleTLSAutoRenew(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if s.domains == nil {
		if wantsSPAJSON(r) {
			writeSPAError(w, http.StatusServiceUnavailable, "Domain settings are not configured")
			return
		}
		http.Error(w, "Domain settings are not configured", http.StatusServiceUnavailable)
		return
	}
	if !parseFormOrError(w, r, "Invalid TLS settings") {
		return
	}
	siteID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || siteID <= 0 {
		http.NotFound(w, r)
		return
	}
	enabled := parseFormBool(r, "tls_auto_renew")
	if err = s.domains.SetTLSAutoRenew(r.Context(), user, siteID, enabled); err != nil {
		formError(w, r, "Could not update automatic renewal", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "certificate.auto_renew_changed", "site", siteID, map[string]any{"enabled": enabled})
	if wantsSPAJSON(r) {
		writeSPAJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"tls_auto_renew": enabled,
			"notice":         "Certificate auto-renewal updated.",
		})
		return
	}
	http.Redirect(w, r, supportRedirectPath(r, user, "/sites/"+strconv.FormatInt(siteID, 10)+"?tab=ssl&notice=site-settings-saved"), http.StatusSeeOther)
}

func (s *Server) handleSiteSettings(w http.ResponseWriter, r *http.Request, tab string) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if s.domains == nil {
		if wantsSPAJSON(r) {
			writeSPAError(w, http.StatusServiceUnavailable, "Domain settings are not configured")
			return
		}
		http.Error(w, "Domain settings are not configured", http.StatusServiceUnavailable)
		return
	}
	if !parseFormOrError(w, r, "Invalid domain settings") {
		return
	}
	siteID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || siteID <= 0 {
		http.NotFound(w, r)
		return
	}
	inlineHTTPS := r.Form.Get("inline_toggle") == "https_redirect"
	req := types.UpdateSiteSettingsReq{
		SiteID: siteID, Section: tab, DesiredHTTPSRedirect: parseFormBool(r, "desired_https_redirect"),
		PreserveStatus:        inlineHTTPS,
		PreserveHTTPSRedirect: !inlineHTTPS && parseFormBool(r, "preserve_https_redirect") && !r.Form.Has("desired_https_redirect"),
	}
	if !inlineHTTPS {
		req.DesiredStatus = strings.TrimSpace(r.Form.Get("desired_status"))
		req.DesiredPHPVersion = strings.TrimSpace(r.Form.Get("desired_php_version"))
	}
	if err = s.domains.UpdateSiteSettings(r.Context(), user, req); err != nil {
		formError(w, r, "Could not update domain settings", err)
		return
	}
	updated := map[string]any{"tab": tab}
	if !req.PreserveStatus {
		updated["status"] = req.DesiredStatus
	}
	if req.DesiredPHPVersion != "" {
		updated["php_version"] = req.DesiredPHPVersion
	}
	if !req.PreserveHTTPSRedirect {
		updated["https_redirect"] = req.DesiredHTTPSRedirect
	}
	s.recordAudit(r.Context(), user, 0, 0, "site.settings_changed", "site", siteID, updated)
	if wantsSPAJSON(r) {
		response := map[string]any{"ok": true, "notice": "Domain settings saved."}
		if inlineHTTPS {
			response["notice"] = "HTTPS redirect saved. Applying it now."
		}
		if !req.PreserveHTTPSRedirect {
			response["https_redirect"] = req.DesiredHTTPSRedirect
		}
		writeSPAJSON(w, http.StatusOK, response)
		return
	}
	http.Redirect(w, r, supportRedirectPath(r, user, "/sites/"+strconv.FormatInt(siteID, 10)+"?tab="+tab+"&notice=site-settings-saved"), http.StatusSeeOther)
}

func (s *Server) handleUpsertDNSRecord(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if s.domains == nil {
		http.Error(w, "DNS record management is not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid DNS record form")
		return
	}
	siteID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || siteID <= 0 {
		http.NotFound(w, r)
		return
	}
	record := types.DNSRecord{
		ID: parseFormInt64Default(r, "record_id", 0), Host: strings.TrimSpace(r.Form.Get("host")),
		Type: strings.TrimSpace(r.Form.Get("record_type")), Value: strings.TrimSpace(r.Form.Get("value")),
		Priority: parseFormIntDefault(r, "priority", 0), Weight: parseFormIntDefault(r, "weight", 0),
		Port: parseFormIntDefault(r, "port", 0), TTL: parseFormIntDefault(r, "ttl", 3600),
	}
	if err = s.domains.UpsertDNSRecord(r.Context(), user, siteID, record); err != nil {
		formError(w, r, "Could not save DNS record", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "dns.record_saved", "site", siteID, map[string]any{"type": record.Type, "host": record.Host})
	http.Redirect(w, r, supportRedirectPath(r, user, "/sites/"+strconv.FormatInt(siteID, 10)+"?tab=dns&notice=dns-record-saved"), http.StatusSeeOther)
}

func (s *Server) handleDeleteDNSRecord(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if s.domains == nil {
		http.Error(w, "DNS record management is not configured", http.StatusServiceUnavailable)
		return
	}
	siteID, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || siteID <= 0 {
		http.NotFound(w, r)
		return
	}
	recordID, err := strconv.ParseInt(r.PathValue("recordID"), 10, 64)
	if err != nil || recordID <= 0 {
		http.NotFound(w, r)
		return
	}
	if err = s.domains.DeleteDNSRecord(r.Context(), user, siteID, recordID); err != nil {
		formError(w, r, "Could not delete DNS record", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "dns.record_deleted", "site", siteID, map[string]any{"record_id": recordID})
	http.Redirect(w, r, supportRedirectPath(r, user, "/sites/"+strconv.FormatInt(siteID, 10)+"?tab=dns&notice=dns-record-deleted"), http.StatusSeeOther)
}

func (s *Server) handleUpdateOversellSettings(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.quotas == nil {
		http.Error(w, "Settings management is not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid oversell settings form")
		return
	}
	capacity, err := parseFormInt(r, "server_disk_capacity_mb")
	if err != nil {
		formError(w, r, "Invalid oversell settings form", err)
		return
	}
	valkeyCapacity, err := parseFormInt(r, "valkey_capacity_mb")
	if err != nil {
		formError(w, r, "Invalid oversell settings form", err)
		return
	}
	settings := controlquota.Settings{
		OversellPolicy:       strings.TrimSpace(r.Form.Get("oversell_policy")),
		ServerDiskCapacityMB: capacity,
		ValkeyCapacityMB:     valkeyCapacity,
	}
	if err := s.quotas.UpdateSettings(r.Context(), user, settings); err != nil {
		formError(w, r, "Could not update oversell settings", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "settings.oversell_changed", "settings", 1, map[string]any{
		"policy":             settings.OversellPolicy,
		"capacity_mb":        settings.ServerDiskCapacityMB,
		"valkey_capacity_mb": settings.ValkeyCapacityMB,
	})
	redirectAfterPost(w, r, "/tools-settings/capacity?notice=settings-saved")
}

func (s *Server) handleUpdateCurrency(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.quotas == nil {
		http.Error(w, "Settings management is not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Choose a currency from the list.")
		return
	}
	code := strings.TrimSpace(r.Form.Get("currency"))
	if err := s.quotas.UpdateCurrency(r.Context(), user, code); err != nil {
		formError(w, r, "Could not save the currency", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "settings.currency_changed", "settings", 1, map[string]any{"currency": code})
	redirectAfterPost(w, r, "/tools-settings/currency?notice=currency-saved")
}

func (s *Server) handleCreateReseller(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if s.quotas == nil {
		http.Error(w, "Provider management is not configured", http.StatusServiceUnavailable)
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid reseller form")
		return
	}
	planID, err := parseFormInt64(r, "reseller_plan_id")
	if err != nil {
		formError(w, r, "Invalid reseller form", err)
		return
	}
	req := parseCustomerRequest(r)
	req.Password = r.Form.Get("password")
	reseller, err := s.quotas.CreateReseller(r.Context(), user, req, planID)
	if err != nil {
		formError(w, r, "Could not create reseller", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "reseller.created", "reseller", reseller.ID, nil)
	redirectAfterPost(w, r, "/resellers/"+strconv.FormatInt(reseller.ID, 10)+"?notice=reseller-saved")
}

func (s *Server) handleSetResellerStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid reseller status form", 400)
		return
	}
	id, err := parseFormInt64(r, "reseller_id")
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	status := strings.TrimSpace(r.Form.Get("status"))
	if err = s.quotas.SetResellerStatus(r.Context(), user, id, status); err != nil {
		http.Error(w, "Could not update reseller: "+err.Error(), 400)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "reseller.status_changed", "reseller", id, map[string]any{"status": status})
	http.Redirect(w, r, "/resellers/"+strconv.FormatInt(id, 10)+"?notice=reseller-status-saved", 303)
}

func (s *Server) handleBulkResellerStatus(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "Invalid bulk reseller action")
		return
	}
	ids, err := parseFormIDs(r, "reseller_id")
	if err != nil {
		formError(w, r, "Invalid bulk reseller action", err)
		return
	}
	status := strings.TrimSpace(r.Form.Get("status"))
	if err := s.quotas.SetResellerStatuses(r.Context(), user, ids, status); err != nil {
		formError(w, r, "Could not update resellers", err)
		return
	}
	for _, id := range ids {
		s.recordAudit(r.Context(), user, 0, 0, "reseller.status_changed", "reseller", id, map[string]any{"status": status, "bulk": true})
	}
	http.Redirect(w, r, "/resellers?notice=reseller-status-saved", http.StatusSeeOther)
}

func (s *Server) handleUpsertResellerPlan(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid reseller plan form", 400)
		return
	}
	p := types.ResellerPlan{ID: parseFormInt64Default(r, "reseller_plan_id", 0), Name: strings.TrimSpace(r.Form.Get("name")), Description: strings.TrimSpace(r.Form.Get("description")), AllowCustomPlans: parseFormBool(r, "allow_custom_plans"), AllowSSH: parseFormBool(r, "allow_ssh"), AllowDNS: parseFormBool(r, "allow_dns"), AllowTLS: formBoolDefault(r, "allow_tls", true), AllowBackups: formBoolDefault(r, "allow_backups", true), AllowPHPSettings: parseFormBool(r, "allow_php_settings"), IsActive: parseFormBool(r, "is_active")}
	var err error
	fields := []struct {
		name   string
		target *int
	}{{"max_customers", &p.MaxCustomers}, {"max_subscriptions", &p.MaxSubscriptions}, {"disk_mb", &p.DiskMB}, {"max_sites", &p.MaxSites}, {"max_subdomains", &p.MaxSubdomains}, {"max_domain_aliases", &p.MaxDomainAliases}, {"max_databases", &p.MaxDatabases}, {"bandwidth_mb", &p.BandwidthMB}, {"max_mailboxes", &p.MaxMailboxes}, {"max_ftp_accounts", &p.MaxFTPAccounts}, {"max_backups", &p.MaxBackups}, {"backup_storage_mb", &p.BackupStorageMB}}
	for _, f := range fields {
		*f.target, err = parsePlanLimit(r, f.name)
		if err != nil {
			http.Error(w, "Invalid reseller plan: "+err.Error(), 400)
			return
		}
	}
	p.HostingPolicy = controlpolicy.DefaultFromEntitlements(types.SubscriptionEntitlements{
		DiskMB: p.DiskMB, MaxSites: p.MaxSites, MaxDatabases: p.MaxDatabases,
		BandwidthMB: p.BandwidthMB, MaxMailboxes: p.MaxMailboxes,
		MaxBackups: p.MaxBackups, BackupStorageMB: p.BackupStorageMB,
		MaxSubdomains: p.MaxSubdomains, MaxDomainAliases: p.MaxDomainAliases,
		MaxFTPAccounts: p.MaxFTPAccounts, HostingEnabled: true,
		AllowSSH: p.AllowSSH, AllowDNS: p.AllowDNS, AllowTLS: p.AllowTLS,
		AllowBackups: p.AllowBackups, AllowPHPSettings: p.AllowPHPSettings,
	})
	for name, target := range map[string]*int{
		"cpu_percent":         &p.HostingPolicy.Resources.CPUPercent,
		"memory_limit_mb":     &p.HostingPolicy.Resources.MemoryMB,
		"io_read_mbps":        &p.HostingPolicy.Resources.IOReadMBPS,
		"io_write_mbps":       &p.HostingPolicy.Resources.IOWriteMBPS,
		"max_tasks":           &p.HostingPolicy.Resources.MaxTasks,
		"max_database_users":  &p.HostingPolicy.Resources.MaxDatabaseUsers,
		"max_mail_aliases":    &p.HostingPolicy.Resources.MaxMailAliases,
		"max_scheduled_tasks": &p.HostingPolicy.Resources.MaxScheduledTasks,
		"valkey_memory_mb":    &p.HostingPolicy.Resources.ValkeyMemoryMB,
	} {
		*target, err = parsePlanLimitDefault(r, name, 0)
		if err != nil {
			formError(w, r, "Invalid reseller plan", err)
			return
		}
	}
	p.HostingPolicy.Permissions.SFTP = parseFormBool(r, "allow_sftp")
	p.HostingPolicy.Permissions.FTPS = parseFormBool(r, "allow_ftps")
	p.HostingPolicy.Permissions.Logs = parseFormBool(r, "allow_logs")
	p.HostingPolicy.Permissions.WebStatistics = parseFormBool(r, "allow_web_statistics")
	p.HostingPolicy.Logs = statisticsLogsFromForm(r, p.HostingPolicy.Logs)
	p.HostingPolicy.Permissions.Git = parseFormBool(r, "allow_git")
	p.HostingPolicy.Permissions.Staging = parseFormBool(r, "allow_staging")
	p.HostingPolicy.Permissions.Valkey = parseFormBool(r, "allow_valkey")
	p.HostingPolicy.Permissions.ScheduledTasks = parseFormBool(r, "allow_scheduled_tasks")
	if err := applyResellerPHPHostingFields(r, &p.HostingPolicy); err != nil {
		http.Error(w, "Invalid reseller plan: "+err.Error(), http.StatusBadRequest)
		return
	}
	p.HostingPolicy.Access.FTPSEnabled = p.HostingPolicy.Permissions.FTPS
	p.HostingPolicy.Valkey.Enabled = p.HostingPolicy.Permissions.Valkey
	p.HostingPolicy.Valkey.MemoryMB = p.HostingPolicy.Resources.ValkeyMemoryMB
	p.HostingPolicy.PHP.AllowedVersions = normalizeFormList(r.Form["php_versions"])
	if len(p.HostingPolicy.PHP.AllowedVersions) > 0 {
		p.HostingPolicy.PHP.DefaultVersion = p.HostingPolicy.PHP.AllowedVersions[0]
	}
	applyBroadProviderRuntimeCeilings(&p.HostingPolicy)
	p.HostingPolicy.DNS.DedicatedIP = parseFormBool(r, "dedicated_ip")
	p.HostingPolicy.DNS.DNSSEC = parseFormBool(r, "dnssec")
	saved, err := s.quotas.UpsertResellerPlan(r.Context(), user, p)
	if err != nil {
		http.Error(w, "Could not save reseller plan: "+err.Error(), 400)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "reseller_plan.saved", "reseller_plan", saved.ID, nil)
	http.Redirect(w, r, "/service-plans/resellers/"+strconv.FormatInt(saved.ID, 10)+"?notice=reseller-plan-saved", 303)
}

func applyResellerPHPHostingFields(r *http.Request, policy *types.HostingPolicy) error {
	maxWorkers, err := parsePlanLimitDefault(r, "max_php_workers", 0)
	if err != nil {
		return err
	}
	maxReleases, err := parsePlanLimitDefault(r, "max_php_releases", 0)
	if err != nil {
		return err
	}
	maxWordPressSites, err := parsePlanLimitDefault(r, "max_wordpress_sites", 0)
	if err != nil {
		return err
	}
	if policy.SchemaVersion < 4 {
		policy.SchemaVersion = 4
	}
	policy.Resources.MaxPHPWorkers = maxWorkers
	policy.Resources.MaxPHPReleases = maxReleases
	policy.Resources.MaxWordPressSites = maxWordPressSites
	policy.Permissions.Composer = parseFormBool(r, "allow_composer")
	policy.Permissions.ComposerCodeExecution = parseFormBool(r, "allow_composer_code_execution")
	policy.Permissions.ManagedPHPDeployments = parseFormBool(r, "allow_managed_php_deployments")
	policy.Permissions.PHPWorkers = parseFormBool(r, "allow_php_workers")
	policy.Permissions.WordPressToolkit = parseFormBool(r, "allow_wordpress_toolkit")
	policy.Permissions.WildcardTLS = parseFormBool(r, "allow_wildcard_tls")
	policy.Permissions.NodeJS = parseFormBool(r, "allow_nodejs")
	policy.Permissions.Python = parseFormBool(r, "allow_python")
	policy.Permissions.WordPressAutoUpdates = parseFormBool(r, "allow_wordpress_auto_updates")
	policy.Permissions.PostgreSQL = parseFormBool(r, "allow_postgresql")
	policy.Permissions.WordPressMultisite = parseFormBool(r, "allow_wordpress_multisite")
	policy.Permissions.WAF = parseFormBool(r, "allow_waf")
	policy.Permissions.IncrementalBackups = parseFormBool(r, "allow_incremental_backups")

	return nil
}

func applyBroadProviderRuntimeCeilings(policy *types.HostingPolicy) {
	policy.Web.StaticCache = true
	policy.Web.FastCGIMicrocache = true
	policy.Web.Compression = true
	policy.Web.SecurityHeaderPreset = "off"
	policy.PHP.DisplayErrors = true
	policy.PHP.LogErrors = true
	policy.PHP.AllowURLFOpen = true
	policy.PHP.ExecEnabled = true
	policy.PHP.OPcacheEnabled = true
	policy.Mail.Enabled = policy.Resources.MaxMailboxes != 0
	policy.Mail.DKIM = true
	policy.Mail.Webmail = true
	policy.DNS.Enabled = policy.Permissions.DNS

}

func (s *Server) handleTransferCustomer(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid provider transfer", 400)
		return
	}
	customerID, err := parseFormInt64(r, "customer_id")
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	resellerID := parseFormInt64Default(r, "reseller_id", 0)
	if err = s.quotas.TransferCustomer(r.Context(), user, customerID, resellerID); err != nil {
		http.Error(w, "Could not transfer customer: "+err.Error(), 400)
		return
	}
	s.recordAudit(r.Context(), user, customerID, 0, "customer.provider_changed", "customer", customerID, map[string]any{"reseller_id": resellerID})
	http.Redirect(w, r, "/customers/"+strconv.FormatInt(customerID, 10)+"?notice=provider-saved", 303)
}

func (s *Server) handleUpsertAddonPlan(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid add-on form", 400)
		return
	}
	plan, err := parsePlan(r)
	if err != nil {
		http.Error(w, "Invalid add-on form: "+err.Error(), 400)
		return
	}
	addon := types.AddonPlan{ID: parseFormInt64Default(r, "addon_id", 0), Name: plan.Name, Description: plan.Description, IsActive: plan.IsActive, Entitlements: parsedAddonEntitlements(plan)}
	saved, err := s.quotas.UpsertAddonPlan(r.Context(), user, addon)
	if err != nil {
		formError(w, r, "Could not save add-on", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "addon.saved", "addon", saved.ID, nil)
	http.Redirect(w, r, "/service-plans/addons/"+strconv.FormatInt(saved.ID, 10)+"?notice=addon-saved", 303)
}

func pathInt64(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(strings.TrimSpace(r.PathValue("id")), 10, 64)
	if err != nil || id <= 0 {
		return 0, errors.New("valid id is required")
	}
	return id, nil
}
func (s *Server) handleSetSubscriptionAddons(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if err = r.ParseForm(); err != nil {
		http.Error(w, "Invalid add-on assignment", 400)
		return
	}
	var ids []int64
	for _, raw := range r.Form["addon_id"] {
		v, e := strconv.ParseInt(raw, 10, 64)
		if e != nil || v <= 0 {
			http.Error(w, "Invalid add-on id", 400)
			return
		}
		ids = append(ids, v)
	}
	if err = s.quotas.SetSubscriptionAddons(r.Context(), user, id, ids); err != nil {
		formError(w, r, "Could not update add-ons", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, id, "subscription.addons_changed", "subscription", id, map[string]any{"addon_ids": ids})
	http.Redirect(w, r, "/subscriptions/"+strconv.FormatInt(id, 10)+"?notice=addons-saved", 303)
}
func (s *Server) handleSyncSubscription(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if err = s.quotas.SyncSubscription(r.Context(), user, id); err != nil {
		formError(w, r, "Could not synchronize subscription", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, id, "subscription.synced", "subscription", id, nil)
	http.Redirect(w, r, "/subscriptions/"+strconv.FormatInt(id, 10)+"?notice=subscription-synced", 303)
}
func (s *Server) handleSetSubscriptionMode(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireProvider(w, r)
	if !ok {
		return
	}
	id, err := pathInt64(r)
	if err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	if err = r.ParseForm(); err != nil {
		http.Error(w, "Invalid subscription mode", 400)
		return
	}
	mode := strings.TrimSpace(r.Form.Get("sync_mode"))
	custom := types.SubscriptionEntitlements{}
	if mode == "custom" {
		plan, parseErr := parsePlan(r)
		if parseErr != nil {
			http.Error(w, "Invalid custom entitlement: "+parseErr.Error(), http.StatusBadRequest)
			return
		}
		custom = parsedCustomEntitlements(r, plan)
		custom.PlanName = "Custom"
	}
	if err = s.quotas.SetSubscriptionMode(r.Context(), user, id, mode, custom); err != nil {
		formError(w, r, "Could not update subscription mode", err)
		return
	}
	s.recordAudit(r.Context(), user, 0, id, "subscription.mode_changed", "subscription", id, map[string]any{"mode": mode})
	http.Redirect(w, r, "/subscriptions/"+strconv.FormatInt(id, 10)+"?notice=subscription-mode-saved", 303)
}

func parsedPlanEntitlements(plan controlquota.Plan) types.SubscriptionEntitlements {
	return types.SubscriptionEntitlements{
		PlanName: plan.Name, DiskMB: plan.DiskMB, MaxSites: plan.MaxSites,
		MaxDatabases: plan.MaxDatabases, BandwidthMB: plan.BandwidthMB,
		MaxMailboxes: plan.MaxMailboxes, AllowSSH: plan.AllowSSH, AllowDNS: plan.AllowDNS,
		BackupRetentionDays: plan.BackupRetentionDays, PHPAllowlist: plan.PHPAllowlist,
		PHPFPMMaxChildren: plan.PHPFPMMaxChildren, PHPMemoryMB: plan.PHPMemoryMB,
		SiteDiskQuotaMB: plan.SiteDiskQuotaMB, MaxBackups: plan.MaxBackups,
		BackupStorageMB: plan.BackupStorageMB, MaxSubdomains: plan.MaxSubdomains,
		MaxDomainAliases: plan.MaxDomainAliases, MaxFTPAccounts: plan.MaxFTPAccounts,
		ValidityDays: plan.ValidityDays, HostingEnabled: plan.HostingEnabled,
		DefaultPHPVersion: plan.DefaultPHPVersion, AllowTLS: plan.AllowTLS,
		AllowBackups: plan.AllowBackups, AllowPHPSettings: plan.AllowPHPSettings,
		OverusePolicy: plan.OverusePolicy, DiskWarningPercent: plan.DiskWarningPercent,
		TrafficWarningPercent: plan.TrafficWarningPercent, ServicePresets: plan.Presets,
		HostingPolicy: plan.HostingPolicy,
	}
}

func parsedAddonEntitlements(plan controlquota.Plan) types.SubscriptionEntitlements {
	entitlements := parsedPlanEntitlements(plan)
	entitlements.HostingEnabled = false
	entitlements.DefaultPHPVersion = ""
	entitlements.ValidityDays = 0
	entitlements.ServicePresets.Hosting.DefaultPHPVersion = ""
	entitlements.HostingPolicy.Permissions.Hosting = false
	entitlements.HostingPolicy.PHP.DefaultVersion = ""
	entitlements.HostingPolicy.Web.PreferredDomain = ""
	return entitlements
}

func parsedCustomEntitlements(r *http.Request, plan controlquota.Plan) types.SubscriptionEntitlements {
	entitlements := parsedPlanEntitlements(plan)
	entitlements.PreserveHostingPolicy = true
	_, engineEdited := r.Form["logs_statistics_engine"]
	_, legacyEdited := r.Form["logs_statistics_enabled"]
	entitlements.StatisticsEdited = engineEdited || legacyEdited
	if _, submitted := r.Form["default_php_version"]; submitted || !entitlements.HostingEnabled || entitlements.DefaultPHPVersion != "" {
		return entitlements
	}
	versions := normalizeFormList(strings.Split(entitlements.PHPAllowlist, ","))
	if len(versions) > 0 {
		entitlements.DefaultPHPVersion = versions[0]
		entitlements.ServicePresets.Hosting.DefaultPHPVersion = versions[0]
	}
	return entitlements
}

func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) (auth.SessionUser, bool) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return auth.SessionUser{}, false
	}
	if user.Role != auth.RoleAdmin {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return auth.SessionUser{}, false
	}
	return user, true
}

func (s *Server) requireProvider(w http.ResponseWriter, r *http.Request) (auth.SessionUser, bool) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return auth.SessionUser{}, false
	}
	if user.Role != auth.RoleAdmin && user.Role != auth.RoleReseller {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return auth.SessionUser{}, false
	}
	return user, true
}

// currentUser writes the authentication failure response before returning false.
// A custom missing-session response preserves endpoint-specific JSON contracts.
func (s *Server) currentUser(w http.ResponseWriter, r *http.Request, missingSession ...func()) (auth.SessionUser, bool) {
	cookie, err := r.Cookie(SessionCookieName)
	if err == nil {
		user, err := s.sessions.Authenticate(r.Context(), cookie.Value)
		if err == nil {
			return user, true
		}
		if !errors.Is(err, auth.ErrSessionNotFound) && !isPrefetchRequest(r) {
			http.Error(w, "Session authentication is unavailable", http.StatusServiceUnavailable)
			return auth.SessionUser{}, false
		}
		if errors.Is(err, auth.ErrSessionNotFound) && !isPrefetchRequest(r) {
			clearSessionCookie(w)
		}
	}

	if r.Header.Get("X-Nakpanel-Fragment") == "main" || isPrefetchRequest(r) {
		w.Header().Set("X-Nakpanel-Location", "/login")
		w.WriteHeader(http.StatusUnauthorized)
	} else if len(missingSession) != 0 {
		missingSession[0]()
	} else {
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	}
	return auth.SessionUser{}, false
}

func sameOriginPostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && !isGitWebhookRequest(r) && !isSameOriginPost(r) {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func limitPostBody(next http.Handler, files FileManagerService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			limit := int64(maxFormBodyBytes)
			if isServerAdminFormRequest(r) {
				limit = maxServerAdminJSONBytes
			}
			if strings.HasPrefix(r.URL.Path, "/database-manager/") {
				limit = 17 << 20
			}
			if r.URL.Path == "/sites" {
				limit = maxSiteFormBytes
			}
			if strings.HasSuffix(r.URL.Path, "/certificates/custom") {
				limit = certificates.MaxBundleBytes
			}
			if migrationUpload(r) {
				limit = migrationFormLimit
			}
			if migrationTransferUpload(r) {
				limit = (32 << 20) + (128 << 10)
			}
			if isMailImportMultipartPreview(r) {
				limit = (128 << 20) + (128 << 10)
			}
			if files != nil && strings.HasSuffix(r.URL.Path, "/files/upload") {
				limit = files.UploadMaxBytes() + fileUploadOverhead
			}
			if r.ContentLength > limit {
				if r.URL.Path == "/sites" && wantsSPAJSON(r) {
					writeSPAError(w, http.StatusRequestEntityTooLarge, "Request body too large")
					return
				}
				http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; connect-src 'self'; form-action 'self'; frame-ancestors 'none'; img-src 'self' data:; object-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func csrfGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Multipart import forms validate CSRF after authenticating and before using the upload.
		if (migrationTransferUpload(r) || isMailImportMultipartPreview(r)) && r.Header.Get("X-Nakpanel-CSRF") == "" {
			next.ServeHTTP(w, r)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path == "/login" || isGitWebhookRequest(r) || strings.HasPrefix(r.URL.Path, "/database-manager/") {
			next.ServeHTTP(w, r)
			return
		}
		if r.URL.Path == "/login/passkey/begin" || r.URL.Path == "/login/passkey/finish" {
			cookie, err := r.Cookie(passkeyBrowserCookie)
			if err != nil || cookie.Value == "" || subtle.ConstantTimeCompare([]byte(passkeyToken(cookie.Value)), []byte(r.Header.Get("X-Nakpanel-CSRF"))) != 1 {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		// The 2FA challenge is authenticated by its own cookie, so it is
		// matched on path FIRST: a browser can still be holding a stale
		// session cookie (its row revoked by an enrolment or a password
		// reset elsewhere), and deriving the token from that cookie would
		// reject every valid challenge submission and lock the user out.
		if r.URL.Path == "/login/2fa" {
			challenge, challengeErr := r.Cookie(loginChallengeCookieName)
			if challengeErr != nil || challenge.Value == "" {
				// No challenge to validate; the handler redirects to /login.
				next.ServeHTTP(w, r)
				return
			}
			expected := challengeCSRFToken(challenge.Value)
			provided := strings.TrimSpace(r.Header.Get("X-Nakpanel-CSRF"))
			if provided == "" {
				_ = r.ParseForm()
				provided = strings.TrimSpace(r.Form.Get("csrf_token"))
			}
			if subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) != 1 {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if _, err := r.Cookie(SessionCookieName); err != nil {
			next.ServeHTTP(w, r)
			return
		}
		expected := csrfToken(r)
		if expected == "" {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		provided := strings.TrimSpace(r.Header.Get("X-Nakpanel-CSRF"))
		if provided == "" {
			// ParseForm caches partial values even on error. The narrow plan API
			// must reject that first error before a later cached parse hides it.
			if isServerAdminFormRequest(r) {
				if err := parseServerAdminForm(r); err != nil {
					http.Error(w, "Invalid service form", http.StatusBadRequest)
					return
				}
			} else if migrationUpload(r) {
				if err := r.ParseMultipartForm(migrationFormLimit); err != nil {
					http.Error(w, "Invalid migration upload", http.StatusBadRequest)
					return
				}
			} else if strings.HasSuffix(r.URL.Path, "/native-app") {
				if err := parseFileFormValues(r); err != nil {
					http.Error(w, "Invalid native application form", http.StatusBadRequest)
					return
				}
			} else if err := r.ParseForm(); err != nil && isPlanPHPVersionsRequest(r) {
				writePlanPHPError(w, http.StatusBadRequest, "invalid_php_versions", "Malformed PHP version form", 0)
				return
			}
			if strings.HasSuffix(r.URL.Path, "/native-app") || migrationUpload(r) {
				provided = strings.TrimSpace(r.PostForm.Get("csrf_token"))
			} else {
				provided = strings.TrimSpace(r.Form.Get("csrf_token"))
			}
		}
		if subtle.ConstantTimeCompare([]byte(expected), []byte(provided)) != 1 {
			http.Error(w, "Forbidden", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isGitWebhookRequest(r *http.Request) bool {
	return r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/git/hooks/")
}

func csrfToken(r *http.Request) string {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || cookie.Value == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("nakpanel-csrf-v1:" + cookie.Value))
	return fmt.Sprintf("%x", sum[:])
}

// sanitizeNoticeText makes a handler error safe and readable to round-trip
// through a redirect: one line, bounded, no control characters. It is rendered
// as escaped text, never as markup.
func sanitizeNoticeText(message string) string {
	cleaned := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, message)
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	const maxNoticeLength = 240
	if len(cleaned) > maxNoticeLength {
		cleaned = strings.TrimSpace(cleaned[:maxNoticeLength]) + "…"
	}
	return cleaned
}

// formErrorTarget picks where a failed form POST should land: back on the page
// the operator submitted from, so their context survives the failure.
func formErrorTarget(r *http.Request, fallback string) string {
	referer := strings.TrimSpace(r.Header.Get("Referer"))
	if referer == "" || !sameOriginHeader(referer, r) {
		return fallback
	}
	parsed, err := url.Parse(referer)
	if err != nil || parsed.Path == "" || parsed.Path == "/" {
		return fallback
	}
	query := parsed.Query()
	query.Del("notice")
	query.Del("error")
	target := parsed.Path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	return target
}

// redirectFormError returns the operator to their form with an actionable
// message. Before this, 163 failure paths replaced the whole panel with an
// unstyled 400 and discarded everything the user had typed.
// formFailure reports a failed form submission. SPA callers get JSON; a normal
// browser POST is redirected back to the form it came from with the reason,
// instead of an unstyled 4xx page that discards everything the operator typed.
func formFailure(w http.ResponseWriter, r *http.Request, message string) {
	fieldFailure(w, r, http.StatusBadRequest, "", message)
}

// fieldFailure names the form field a refusal belongs to. Scripted callers keep
// the form open with everything still in it and show the message beside that
// field; a plain browser POST returns to the form with the message on top.
func fieldFailure(w http.ResponseWriter, r *http.Request, status int, field, message string) {
	if wantsSPAJSON(r) || wantsWorkspaceFragment(r) {
		if field == "" {
			field = userFacingErrorField(message)
		}
		writeSPAJSON(w, status, map[string]any{"ok": false, "error": message, "field": field})
		return
	}
	redirectFormError(w, r, "/dashboard", message)
}

func redirectFormError(w http.ResponseWriter, r *http.Request, fallback, message string) {
	setFormError(w, message)
	http.Redirect(w, r, formErrorTarget(r, fallback), http.StatusSeeOther)
}

func setFormError(w http.ResponseWriter, message string) {
	http.SetCookie(w, &http.Cookie{
		Name:     FormErrorCookieName,
		Value:    url.QueryEscape(sanitizeNoticeText(message)),
		Path:     "/",
		MaxAge:   formErrorCookieTTL,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// FormErrorCookieName carries a failed POST's message across the redirect back
// to the form.
//
// The message deliberately does NOT travel in the query string. A reflected
// parameter would let anyone craft a link that renders arbitrary text inside
// the panel's own error banner — a convincing phishing surface on an
// authenticated admin tool. A server-set, one-shot cookie carries the same
// text with no attacker-controllable path into it.
const FormErrorCookieName = "nakpanel_form_error"

// formErrorCookieTTL only has to outlive one redirect.
const formErrorCookieTTL = 30

// takeFormError reads the message and immediately expires the cookie, so a
// failure is reported once instead of on every later page view.
func takeFormError(w http.ResponseWriter, r *http.Request) string {
	// Intent fetches must leave one-shot state for the real page request.
	if isPrefetchRequest(r) {
		return ""
	}
	cookie, err := r.Cookie(FormErrorCookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return ""
	}
	http.SetCookie(w, &http.Cookie{
		Name:     FormErrorCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
	decoded, decodeErr := url.QueryUnescape(cookie.Value)
	if decodeErr != nil {
		return ""
	}
	return sanitizeNoticeText(decoded)
}

func redirectAfterPost(w http.ResponseWriter, r *http.Request, target string) {
	http.Redirect(w, r, target, http.StatusSeeOther)
}

func isSameOriginPost(r *http.Request) bool {
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		return sameOriginHeader(origin, r)
	}
	if referer := strings.TrimSpace(r.Header.Get("Referer")); referer != "" {
		return sameOriginHeader(referer, r)
	}
	return true
}

func sameOriginHeader(value string, r *http.Request) bool {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return false
	}
	if !strings.EqualFold(parsed.Host, r.Host) {
		return false
	}
	if r.TLS != nil && parsed.Scheme != "https" {
		return false
	}
	if r.TLS == nil && parsed.Scheme != "http" {
		return false
	}
	return true
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Secure:   true,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

// dashboardNotice maps a redirect code to operator-facing text and a severity.
// Every code a handler can emit must appear here: an unlisted code used to
// render nothing at all, so creating a website confirmed silently.
// workspaceNotice resolves the banner for a request: a catalogued success or
// warning code, or an error message returned from a failed form POST.
func workspaceNotice(w http.ResponseWriter, r *http.Request) (string, dashboard.NoticeKind) {
	if failure := takeFormError(w, r); failure != "" {
		return failure, dashboard.NoticeError
	}
	return dashboardNotice(r.URL.Query().Get("notice"))
}

func dashboardNotice(code string) (string, dashboard.NoticeKind) {
	if text, ok := noticeCatalogue[code]; ok {
		return text.message, text.kind
	}
	return "", ""
}

type noticeEntry struct {
	message string
	kind    dashboard.NoticeKind
}

var noticeCatalogue = map[string]noticeEntry{
	"integration-saved": {"Integration preference saved.", dashboard.NoticeSuccess},
	"migration-staged":  {"Files verified and staged beside public_html. Review the migration directory before publishing.", dashboard.NoticeSuccess},
	// Provisioning
	"subdomain-created":        {"Subdomain created successfully.", dashboard.NoticeSuccess},
	"website-created":          {"Website created successfully.", dashboard.NoticeSuccess},
	"website-secured":          {"Website created and secured.", dashboard.NoticeSuccess},
	"database-queued":          {"Creating the database now. Its status updates by itself.", dashboard.NoticeSuccess},
	"database-select":          {"Select a database to open phpMyAdmin.", dashboard.NoticeSuccess},
	"database-password-queued": {"Changing the password now. Wait for Ready to connect before updating your application.", dashboard.NoticeSuccess},
	"certificate-queued":       {"Certificate requested. The result appears under SSL/TLS.", dashboard.NoticeInfo},
	"backup-file-restored":     {"Missing file restored from backup. Other files and databases were left unchanged.", dashboard.NoticeSuccess},
	"backup-queued":            {"Backup started. Its status updates by itself.", dashboard.NoticeSuccess},
	"backups-removing":         {"Removing backups now. They count against the plan until their files are removed.", dashboard.NoticeInfo},
	"restore-queued":           {"Restore started. Its status updates by itself.", dashboard.NoticeSuccess},
	"webmail-queued":           {"Setting up webmail now.", dashboard.NoticeSuccess},
	"dns-queued":               {"Setting up DNS now.", dashboard.NoticeSuccess},
	"reconcile-queued":         {"Refreshing the server configuration now.", dashboard.NoticeSuccess},
	"staging-queued":           {"Staging copy started. The target is backed up first.", dashboard.NoticeSuccess},
	"git-deploy-queued":        {"Deployment started. You can roll back to the previous version.", dashboard.NoticeSuccess},
	"task-queued":              {"Task started. Its result appears in the task list.", dashboard.NoticeSuccess},

	// Mail
	"mail-settings-saved":     {"Mail settings saved. Applying them now.", dashboard.NoticeSuccess},
	"mail-restart-queued":     {"Restarting the mail service now.", dashboard.NoticeSuccess},
	"mail-reconfigure-queued": {"Applying the mail server settings now.", dashboard.NoticeSuccess},

	// Accounts, plans and policy
	"cache-saved":                   {"Valkey settings saved. Refresh to check the service status.", dashboard.NoticeSuccess},
	"cache-flush":                   {"Cache flush requested for all sites in this subscription.", dashboard.NoticeSuccess},
	"mail-rules-saved":              {"Mailbox rules verified in Stalwart.", dashboard.NoticeSuccess},
	"service-saved":                 {"Settings saved. Applying them to the server now.", dashboard.NoticeSuccess},
	"quota-saved":                   {"Account quota saved.", dashboard.NoticeSuccess},
	"plan-saved":                    {"Plan saved.", dashboard.NoticeSuccess},
	"plan-deleted":                  {"Plan deleted.", dashboard.NoticeSuccess},
	"plan-status-saved":             {"Plan status updated.", dashboard.NoticeSuccess},
	"addon-saved":                   {"Add-on plan saved.", dashboard.NoticeSuccess},
	"rotation-saved":                {"Website backup rotation saved.", dashboard.NoticeSuccess},
	"rotation-auth":                 {"Authorize with your administrator password above and try again.", dashboard.NoticeError},
	"rotation-changed":              {"Another administrator updated rotation. Review the current settings.", dashboard.NoticeError},
	"addons-saved":                  {"Add-on plans updated.", dashboard.NoticeSuccess},
	"reseller-plan-saved":           {"Reseller plan saved.", dashboard.NoticeSuccess},
	"reseller-saved":                {"Reseller saved.", dashboard.NoticeSuccess},
	"reseller-status-saved":         {"Reseller status updated.", dashboard.NoticeSuccess},
	"provider-saved":                {"Provider assignment saved.", dashboard.NoticeSuccess},
	"policy-saved":                  {"Settings saved. Applying them to the server now.", dashboard.NoticeSuccess},
	"subscription-saved":            {"Subscription assigned.", dashboard.NoticeSuccess},
	"subscription-status-saved":     {"Subscription status updated. Applying it to the server now.", dashboard.NoticeSuccess},
	"subscription-plan-saved":       {"Subscription plan updated.", dashboard.NoticeSuccess},
	"subscription-subscriber-saved": {"Subscription moved to the chosen customer.", dashboard.NoticeSuccess},
	"subscription-mode-saved":       {"Subscription mode updated.", dashboard.NoticeSuccess},
	"subscription-synced":           {"Subscription synchronised with its plan.", dashboard.NoticeSuccess},
	"customer-saved":                {"Customer saved.", dashboard.NoticeSuccess},
	"customer-deleted":              {"Customer deleted.", dashboard.NoticeSuccess},
	"subscription-deleting":         {"Deletion started. Follow it in Activity.", dashboard.NoticeInfo},
	"customer-login-saved":          {"Customer login saved.", dashboard.NoticeSuccess},
	"customer-status-saved":         {"Customer status updated.", dashboard.NoticeSuccess},
	"settings-saved":                {"Capacity policy saved.", dashboard.NoticeSuccess},
	"currency-saved":                {"Currency saved.", dashboard.NoticeSuccess},
	"brand-saved":                   {"Reseller branding saved.", dashboard.NoticeSuccess},
	"sites-updating":                {"Websites changed. Applying the changes now.", dashboard.NoticeSuccess},
	"sites-backing-up":              {"Backups started. Follow them in Activity.", dashboard.NoticeSuccess},
	"site-settings-saved":           {"Settings saved. Applying them now.", dashboard.NoticeSuccess},

	// DNS template surface — every one of these was silent before.
	"dns-record-saved":            {"DNS record saved. Updating DNS now.", dashboard.NoticeSuccess},
	"dns-record-deleted":          {"DNS record deleted. Updating DNS now.", dashboard.NoticeSuccess},
	"dns-record-restored":         {"DNS record restored to the template value.", dashboard.NoticeSuccess},
	"dns-soa-saved":               {"SOA template saved.", dashboard.NoticeSuccess},
	"dns-subdomain-mode-saved":    {"Subdomain zone placement saved.", dashboard.NoticeSuccess},
	"dns-sync-started":            {"DNS synchronisation started.", dashboard.NoticeSuccess},
	"ip-saved":                    {"Hosting address settings saved.", dashboard.NoticeSuccess},
	"dns-template-saved":          {"DNS template saved.", dashboard.NoticeSuccess},
	"dns-template-started":        {"DNS template application started.", dashboard.NoticeSuccess},
	"dns-template-reset":          {"DNS template reset to defaults.", dashboard.NoticeSuccess},
	"dns-template-record-saved":   {"Template record saved.", dashboard.NoticeSuccess},
	"dns-template-record-deleted": {"Template record deleted.", dashboard.NoticeSuccess},
	"dns-zone-mode-saved":         {"Zone placement saved.", dashboard.NoticeSuccess},
	"dns-zone-reset":              {"Zone reset to the global template.", dashboard.NoticeSuccess},

	// Files
	"file-uploaded":              {"Upload complete.", dashboard.NoticeSuccess},
	"file-created":               {"File or folder created.", dashboard.NoticeSuccess},
	"file-saved":                 {"File saved.", dashboard.NoticeSuccess},
	"file-renamed":               {"Item renamed.", dashboard.NoticeSuccess},
	"file-copied":                {"Selected items copied.", dashboard.NoticeSuccess},
	"file-moved":                 {"Selected items moved.", dashboard.NoticeSuccess},
	"file-deleted":               {"Selected items deleted.", dashboard.NoticeSuccess},
	"file-archived":              {"ZIP archive created.", dashboard.NoticeSuccess},
	"file-extracted":             {"Archive extracted.", dashboard.NoticeSuccess},
	"file-permissions":           {"Permissions updated.", dashboard.NoticeSuccess},
	"native-app-updated":         {"Application updated.", dashboard.NoticeSuccess},
	"php-application-saved":      {"Application settings saved. Applying them to the server now.", dashboard.NoticeSuccess},
	"php-deployment-queued":      {"Deployment started.", dashboard.NoticeSuccess},
	"php-rollback-queued":        {"Rollback started.", dashboard.NoticeSuccess},
	"php-environment-saved":      {"PHP environment variable saved.", dashboard.NoticeSuccess},
	"php-environment-deleted":    {"PHP environment variable deleted.", dashboard.NoticeSuccess},
	"php-worker-saved":           {"Worker saved. Applying it to the server now.", dashboard.NoticeSuccess},
	"php-worker-state-saved":     {"PHP worker state updated.", dashboard.NoticeSuccess},
	"php-worker-deleted":         {"PHP worker deleted.", dashboard.NoticeSuccess},
	"php-reconcile-queued":       {"Checking the application on the server now.", dashboard.NoticeSuccess},
	"wordpress-install-queued":   {"WordPress installation started. Its database is created first.", dashboard.NoticeSuccess},
	"wordpress-policy-saved":     {"WordPress update policy saved.", dashboard.NoticeSuccess},
	"wordpress-operation-queued": {"WordPress change queued. Follow its progress in Activity.", dashboard.NoticeSuccess},
	"wordpress-uninstall-queued": {"WordPress removal queued. The domain and hosting settings will stay in place.", dashboard.NoticeSuccess},
	"wordpress-detached":         {"WordPress tracking detached. Site files and databases were left unchanged.", dashboard.NoticeSuccess},

	// Outcomes that are not successes. These rendered in success green before.
	"subscription-warning":       {"Subscription assigned with an oversell warning.", dashboard.NoticeWarning},
	"subscription-site-warning":  {"Customer and subscription were created, but the first website could not be started. Add it again from this subscription.", dashboard.NoticeWarning},
	"wordpress-input-error":      {"The WordPress request was not valid. Review the form and try again.", dashboard.NoticeError},
	"wordpress-disabled":         {"WordPress Toolkit is disabled by this subscription. Update and synchronize its service plan first.", dashboard.NoticeError},
	"wordpress-limit-reached":    {"This subscription has reached its WordPress site limit.", dashboard.NoticeError},
	"wordpress-resource-limit":   {"The subscription has reached a resource limit. Free backup or database capacity, or ask your provider to increase the allowance, then try again.", dashboard.NoticeError},
	"webhook-conflict":           {"Webhook settings changed. Review the current receiver and options before saving again.", dashboard.NoticeError},
	"webhook-saved":              {"Webhook preferences saved. Enabled deliveries run on the next check.", dashboard.NoticeSuccess},
	"wordpress-conflict":         {"The WordPress operation cannot run in the site's current state. Refresh the workspace and check the active subscription.", dashboard.NoticeError},
	"wordpress-unavailable":      {"WordPress Toolkit is temporarily unavailable. Check the agent, secret store, and WP-CLI runtime.", dashboard.NoticeError},
	"wordpress-operation-failed": {"The WordPress change could not be started. Try again.", dashboard.NoticeError},
}

func dashboardNoticeTone(code string) string {
	_, kind := dashboardNotice(code)
	return string(kind)
}

func dashboardTitle(role auth.Role) string {
	switch role {
	case auth.RoleAdmin:
		return "Admin dashboard"
	case auth.RoleReseller:
		return "Reseller dashboard"
	case auth.RoleClient:
		return "Client dashboard"
	default:
		return ""
	}
}

// renderErrorPage sends a complete page of our own with an error status, so the
// generic error page does not replace it.
func renderErrorPage(w http.ResponseWriter, r *http.Request, status int, component templ.Component) {
	var body bytes.Buffer
	if err := component.Render(web.WithPanelHostname(r.Context(), r.Host), &body); err != nil {
		http.Error(w, "Could not render page", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Nakpanel-Complete-Error-Page", "1")
	w.WriteHeader(status)
	_, _ = body.WriteTo(w)
}

func renderPage(w http.ResponseWriter, r *http.Request, component templ.Component) {
	started := time.Now()
	var body bytes.Buffer
	if err := component.Render(web.WithPanelHostname(r.Context(), r.Host), &body); err != nil {
		formFailure(w, r, "Could not render page")
		return
	}
	servertiming.Record(r.Context(), "render", time.Since(started))
	if timing := servertiming.Header(r.Context()); timing != "" {
		w.Header().Set("Server-Timing", timing)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = body.WriteTo(w)
}

func wantsSPAJSON(r *http.Request) bool {
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Nakpanel-SPA")), "true")
}

func writeSPAError(w http.ResponseWriter, status int, message string) {
	writeSPAJSON(w, status, map[string]any{
		"ok":    false,
		"error": message,
	})
}

func writeSPAJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Pragma", "no-cache")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func parseQuotaLimits(r *http.Request) (controlquota.Limits, error) {
	userID, err := parseFormInt64(r, "user_id")
	if err != nil {
		return controlquota.Limits{}, err
	}
	limits := controlquota.Limits{UserID: userID}
	fields := []struct {
		name   string
		target *int
	}{
		{name: "max_sites", target: &limits.MaxSites},
		{name: "max_databases", target: &limits.MaxDatabases},
		{name: "storage_mb", target: &limits.StorageMB},
		{name: "max_backups", target: &limits.MaxBackups},
		{name: "backup_storage_mb", target: &limits.BackupStorageMB},
		{name: "site_disk_quota_mb", target: &limits.SiteDiskQuotaMB},
		{name: "php_max_children", target: &limits.PHPFPMMaxChildren},
		{name: "php_memory_mb", target: &limits.PHPMemoryMB},
	}
	for _, field := range fields {
		value, err := parseFormInt(r, field.name)
		if err != nil {
			return controlquota.Limits{}, err
		}
		*field.target = value
	}
	return limits, nil
}

func parsePlan(r *http.Request) (controlquota.Plan, error) {
	planID, err := parseOptionalFormInt64(r, "plan_id")
	if err != nil {
		return controlquota.Plan{}, err
	}
	price, err := parsePlanPrice(r)
	if err != nil {
		return controlquota.Plan{}, err
	}
	lifecycle := types.PlanLifecycleStatus(strings.TrimSpace(r.Form.Get("lifecycle_status")))
	legacyActive := parseFormBool(r, "is_active")
	if lifecycle == "" {
		switch {
		case legacyActive:
			lifecycle = types.PlanLifecycleActive
		case planID > 0:
			lifecycle = types.PlanLifecycleRetired
		default:
			lifecycle = types.PlanLifecycleDraft
		}
	}
	switch lifecycle {
	case types.PlanLifecycleDraft, types.PlanLifecycleActive, types.PlanLifecycleRetired:
	default:
		return controlquota.Plan{}, fmt.Errorf("unsupported plan lifecycle %q", lifecycle)
	}
	plan := controlquota.Plan{
		ID:                    planID,
		Name:                  strings.TrimSpace(r.Form.Get("name")),
		Description:           strings.TrimSpace(r.Form.Get("description")),
		PriceCents:            price,
		AllowSSH:              parseFormBool(r, "allow_ssh"),
		AllowDNS:              parseFormBool(r, "allow_dns"),
		PHPAllowlist:          strings.TrimSpace(r.Form.Get("php_allowlist")),
		IsActive:              lifecycle == types.PlanLifecycleActive,
		LifecycleStatus:       lifecycle,
		ChangeReason:          strings.TrimSpace(r.Form.Get("change_reason")),
		OverusePolicy:         types.PlanOverusePolicy(strings.TrimSpace(r.Form.Get("overuse_policy"))),
		DiskWarningPercent:    parseFormIntDefault(r, "disk_warning_percent", 80),
		TrafficWarningPercent: parseFormIntDefault(r, "traffic_warning_percent", 80),
		HostingEnabled:        formBoolDefault(r, "hosting_enabled", true),
		DefaultPHPVersion:     strings.TrimSpace(r.Form.Get("default_php_version")),
		AllowTLS:              formBoolDefault(r, "allow_tls", true),
		AllowBackups:          formBoolDefault(r, "allow_backups", true),
		AllowPHPSettings:      parseFormBool(r, "allow_php_settings"),
	}
	if versions := r.Form["php_versions"]; len(versions) > 0 {
		plan.PHPAllowlist = strings.Join(normalizeFormList(versions), ",")
	}
	fields := []struct {
		name     string
		target   *int
		fallback int
	}{
		{name: "disk_mb", target: &plan.DiskMB},
		{name: "max_sites", target: &plan.MaxSites},
		{name: "max_databases", target: &plan.MaxDatabases},
		{name: "bandwidth_mb", target: &plan.BandwidthMB, fallback: -1},
		{name: "max_mailboxes", target: &plan.MaxMailboxes},
		{name: "backup_retention_days", target: &plan.BackupRetentionDays},
		{name: "php_max_children", target: &plan.PHPFPMMaxChildren},
		{name: "php_memory_mb", target: &plan.PHPMemoryMB},
		{name: "site_disk_quota_mb", target: &plan.SiteDiskQuotaMB},
		{name: "max_backups", target: &plan.MaxBackups},
		{name: "backup_storage_mb", target: &plan.BackupStorageMB},
		{name: "max_subdomains", target: &plan.MaxSubdomains},
		{name: "max_domain_aliases", target: &plan.MaxDomainAliases},
		{name: "max_ftp_accounts", target: &plan.MaxFTPAccounts},
		{name: "validity_days", target: &plan.ValidityDays, fallback: -1},
	}
	for _, field := range fields {
		value, err := parsePlanLimitDefault(r, field.name, field.fallback)
		if err != nil {
			return controlquota.Plan{}, err
		}
		*field.target = value
	}
	plan.Presets = types.PlanServicePresets{SchemaVersion: 1,
		Hosting:     types.HostingPreset{WebServer: formStringDefault(r, "hosting_web_server", "nginx"), PreferredDomain: formStringDefault(r, "preferred_domain", "none"), DefaultPHPVersion: plan.DefaultPHPVersion, AllowedPHPVersions: normalizeFormList(strings.Split(plan.PHPAllowlist, ","))},
		PHP:         types.PHPPreset{MaxExecutionSeconds: parseFormIntDefault(r, "php_max_execution_seconds", 30), MaxInputSeconds: parseFormIntDefault(r, "php_max_input_seconds", 60), PostMaxMB: parseFormIntDefault(r, "php_post_max_mb", 128), UploadMaxMB: parseFormIntDefault(r, "php_upload_max_mb", 128), FPMMaxRequests: parseFormIntDefault(r, "php_fpm_max_requests", 500), DisplayErrors: parseFormBool(r, "php_display_errors"), LogErrors: formBoolDefault(r, "php_log_errors", true), AllowURLFOpen: parseFormBool(r, "php_allow_url_fopen")},
		Mail:        types.MailPreset{WebmailEnabled: parseFormBool(r, "mail_webmail_enabled"), SpamFilter: parseFormBool(r, "mail_spam_filter"), DKIM: parseFormBool(r, "mail_dkim"), DMARCPolicy: formStringDefault(r, "mail_dmarc_policy", "none")},
		DNS:         types.DNSPreset{Mode: formStringDefault(r, "dns_mode", "primary"), DefaultTTL: parseFormIntDefault(r, "dns_default_ttl", 3600)},
		Performance: types.PerformancePreset{MaxConnections: parseFormIntDefault(r, "performance_max_connections", 0), StaticFileCache: parseFormBool(r, "performance_static_cache")},
		Logs:        types.LogsPreset{RotationEnabled: formBoolDefault(r, "logs_rotation_enabled", true), RetentionDays: parseFormIntDefault(r, "logs_retention_days", 14), StatisticsEnabled: parseFormBool(r, "logs_statistics_enabled")},
	}
	plan.Presets.Logs = statisticsLogsFromForm(r, plan.Presets.Logs)
	dnsMode := plan.Presets.DNS.Mode
	switch dnsMode {
	case "primary", "authoritative", "":
		dnsMode = "authoritative"
	case "secondary", "external":
		dnsMode = "external"
	}
	valkeyMemory, err := parsePlanLimitDefault(r, "valkey_memory_mb", 0)
	if err != nil {
		return controlquota.Plan{}, err
	}
	plan.HostingPolicy = types.HostingPolicy{
		SchemaVersion: 5,
		Logs:          plan.Presets.Logs,
		Resources: types.HostingResourcePolicy{
			DiskMB: plan.DiskMB, TrafficMB: plan.BandwidthMB, MaxSites: plan.MaxSites,
			MaxDatabases: plan.MaxDatabases, MaxMailboxes: plan.MaxMailboxes,
			MaxSFTPIdentities: plan.MaxFTPAccounts, MaxBackups: plan.MaxBackups,
			BackupStorageMB: plan.BackupStorageMB, MaxFTPAccounts: plan.MaxFTPAccounts,
			ValkeyMemoryMB: valkeyMemory,
		},
		Permissions: types.HostingPermissionPolicy{
			Hosting: plan.HostingEnabled, SSH: plan.AllowSSH, SFTP: parseFormBool(r, "allow_sftp"),
			ScheduledTasks: parseFormBool(r, "allow_scheduled_tasks"), DNS: plan.AllowDNS, TLS: plan.AllowTLS,
			Mail: parseFormBool(r, "allow_mail"), Databases: plan.MaxDatabases != 0, Backups: plan.AllowBackups,
			PHPSettings: plan.AllowPHPSettings, CGI: parseFormBool(r, "allow_cgi"),
			FTPS: parseFormBool(r, "allow_ftps"), Logs: formBoolDefault(r, "allow_logs", true),
			Git: parseFormBool(r, "allow_git"), Staging: parseFormBool(r, "allow_staging"),
			Valkey: parseFormBool(r, "allow_valkey"), Composer: parseFormBool(r, "allow_composer"),
			ComposerCodeExecution: parseFormBool(r, "allow_composer_code_execution"),
			ManagedPHPDeployments: parseFormBool(r, "allow_managed_php_deployments"), PHPWorkers: parseFormBool(r, "allow_php_workers"),
			WordPressToolkit:     parseFormBool(r, "allow_wordpress_toolkit"),
			WildcardTLS:          parseFormBool(r, "allow_wildcard_tls"),
			NodeJS:               parseFormBool(r, "allow_nodejs"),
			Python:               parseFormBool(r, "allow_python"),
			WordPressAutoUpdates: parseFormBool(r, "allow_wordpress_auto_updates"),
			PostgreSQL:           parseFormBool(r, "allow_postgresql"),
			WordPressMultisite:   parseFormBool(r, "allow_wordpress_multisite"),
			WAF:                  parseFormBool(r, "allow_waf"),
			IncrementalBackups:   parseFormBool(r, "allow_incremental_backups"),

			WebStatistics: parseFormBool(r, "allow_web_statistics"),
		},
		Web: types.HostingWebPolicy{
			PreferredDomain: plan.Presets.Hosting.PreferredDomain, MaxConnections: plan.Presets.Performance.MaxConnections,
			StaticCache: plan.Presets.Performance.StaticFileCache, FastCGIMicrocache: parseFormBool(r, "fastcgi_microcache"),
			IndexFiles:         formStringDefault(r, "web_index_files", "index.php index.html"),
			RequestBodyLimitMB: parseFormIntDefault(r, "web_request_body_mb", plan.Presets.PHP.PostMaxMB),
			Compression:        formBoolDefault(r, "web_compression", true), CacheTTLSeconds: parseFormIntDefault(r, "web_cache_ttl_seconds", 300),
			ConnectTimeoutSecs:   parseFormIntDefault(r, "web_connect_timeout_seconds", 5),
			ReadTimeoutSecs:      parseFormIntDefault(r, "web_read_timeout_seconds", 60),
			SecurityHeaderPreset: formStringDefault(r, "web_security_headers", "balanced"),
			RequestFilter:        strings.TrimSpace(r.Form.Get("web_request_filter")),
		},
		PHP: types.HostingPHPPolicy{
			DefaultVersion: plan.DefaultPHPVersion, AllowedVersions: normalizeFormList(strings.Split(plan.PHPAllowlist, ",")),
			FPMMaxChildren: plan.PHPFPMMaxChildren, FPMMaxRequests: plan.Presets.PHP.FPMMaxRequests,
			MemoryLimitMB: plan.PHPMemoryMB, MaxExecutionSeconds: plan.Presets.PHP.MaxExecutionSeconds,
			MaxInputSeconds: plan.Presets.PHP.MaxInputSeconds, PostMaxMB: plan.Presets.PHP.PostMaxMB,
			UploadMaxMB: plan.Presets.PHP.UploadMaxMB, DisplayErrors: plan.Presets.PHP.DisplayErrors,
			LogErrors: plan.Presets.PHP.LogErrors, AllowURLFOpen: plan.Presets.PHP.AllowURLFOpen,
			ExecEnabled: parseFormBool(r, "php_exec_enabled"), FPMMode: formStringDefault(r, "php_fpm_mode", "ondemand"),
			FPMIdleTimeoutSecs:   parseFormIntDefault(r, "php_fpm_idle_timeout_seconds", 10),
			RequestTerminateSecs: parseFormIntDefault(r, "php_request_terminate_seconds", plan.Presets.PHP.MaxExecutionSeconds+5),
			OPcacheEnabled:       formBoolDefault(r, "php_opcache_enabled", true),
			OPcacheMemoryMB:      parseFormIntDefault(r, "php_opcache_memory_mb", 128),
		},
		Mail: types.HostingMailPolicy{Enabled: parseFormBool(r, "allow_mail"), DKIM: plan.Presets.Mail.DKIM, DMARCPolicy: plan.Presets.Mail.DMARCPolicy, SpamFilter: plan.Presets.Mail.SpamFilter, Webmail: plan.Presets.Mail.WebmailEnabled, Autoresponders: parseFormBool(r, "mail_autoresponders"), CatchAll: parseFormBool(r, "mail_catch_all")},
		DNS:  types.HostingDNSPolicy{Enabled: plan.AllowDNS, Mode: dnsMode, DefaultTTL: plan.Presets.DNS.DefaultTTL, DedicatedIP: parseFormBool(r, "dedicated_ip"), DNSSEC: parseFormBool(r, "dnssec")},
		Access: types.HostingAccessPolicy{
			ShellMode: formStringDefault(r, "shell_mode", "disabled"),
			SFTPOnly:  true, SSHIdleTimeoutMins: parseFormIntDefault(r, "ssh_idle_timeout_minutes", 30),
			FTPSEnabled: parseFormBool(r, "allow_ftps"), FTPSPassiveStart: 49152, FTPSPassiveEnd: 49252,
		},
		Backups: types.HostingBackupPolicy{Enabled: plan.AllowBackups, RetentionDays: plan.BackupRetentionDays, Schedule: strings.TrimSpace(r.Form.Get("backup_schedule"))},
		Valkey: types.HostingValkeyPolicy{
			Enabled: parseFormBool(r, "allow_valkey"), MemoryMB: valkeyMemory,
			MaxClients:         parseFormIntDefault(r, "valkey_max_clients", 64),
			IdleTimeoutSeconds: parseFormIntDefault(r, "valkey_idle_timeout_seconds", 300),
			EvictionPolicy:     formStringDefault(r, "valkey_eviction_policy", "allkeys-lru"), CPUPercent: parseFormIntDefault(r, "valkey_cpu_percent", 25),
			ProcessLimit: parseFormIntDefault(r, "valkey_process_limit", 64),
		},
	}
	for name, target := range map[string]*int{
		"cpu_percent": &plan.HostingPolicy.Resources.CPUPercent, "memory_limit_mb": &plan.HostingPolicy.Resources.MemoryMB,
		"io_read_mbps": &plan.HostingPolicy.Resources.IOReadMBPS, "io_write_mbps": &plan.HostingPolicy.Resources.IOWriteMBPS,
		"max_tasks": &plan.HostingPolicy.Resources.MaxTasks, "max_database_users": &plan.HostingPolicy.Resources.MaxDatabaseUsers,
		"max_mail_aliases": &plan.HostingPolicy.Resources.MaxMailAliases, "max_scheduled_tasks": &plan.HostingPolicy.Resources.MaxScheduledTasks,
		"max_php_workers": &plan.HostingPolicy.Resources.MaxPHPWorkers, "max_php_releases": &plan.HostingPolicy.Resources.MaxPHPReleases,
		"max_wordpress_sites":     &plan.HostingPolicy.Resources.MaxWordPressSites,
		"request_rate_per_second": &plan.HostingPolicy.Web.RequestRatePerSecond, "request_burst": &plan.HostingPolicy.Web.RequestBurst,
		"domain_recipients_per_hour":   &plan.HostingPolicy.Mail.DomainRecipientsPerHour,
		"mailbox_recipients_per_hour":  &plan.HostingPolicy.Mail.MailboxRecipientsPerHour,
		"mailbox_quota_mb":             &plan.HostingPolicy.Mail.MailboxQuotaMB,
		"external_recipients_per_hour": &plan.HostingPolicy.Mail.ExternalRecipientsPerHour,
	} {
		value, parseErr := parsePlanLimitDefault(r, name, 0)
		if parseErr != nil {
			return controlquota.Plan{}, parseErr
		}
		*target = value
	}
	if !types.ValidValkeyEvictionPolicy(plan.HostingPolicy.Valkey.EvictionPolicy) {
		return controlquota.Plan{}, errors.New("unsupported Valkey eviction policy")
	}
	return plan, nil
}

func statisticsLogsFromForm(r *http.Request, logs types.LogsPreset) types.LogsPreset {
	if values, present := r.Form["logs_statistics_engine"]; present && len(values) > 0 {
		logs.StatisticsEngine = strings.TrimSpace(values[0])
	} else if _, present := r.Form["logs_statistics_enabled"]; present {
		logs.StatisticsEngine = ""
		logs.StatisticsEnabled = parseFormBool(r, "logs_statistics_enabled")
	}
	return controlpolicy.NormalizeLogs(logs)
}

func parsePlanLimitDefault(r *http.Request, name string, fallback int) (int, error) {
	if strings.TrimSpace(r.Form.Get(name)) == "" && !parseFormBool(r, name+"_unlimited") {
		return fallback, nil
	}
	return parsePlanLimit(r, name)
}

func parsePlanLimit(r *http.Request, name string) (int, error) {
	if parseFormBool(r, name+"_unlimited") {
		return -1, nil
	}
	if strings.TrimSpace(r.Form.Get(name)) == "" {
		return 0, nil
	}
	value, err := parseFormIntAllowUnlimited(r, name)
	if err != nil {
		return 0, err
	}
	if value == -1 {
		return -1, nil
	}
	factor := 1
	switch strings.ToUpper(strings.TrimSpace(r.Form.Get(name + "_unit"))) {
	case "", "MB", "COUNT", "DAYS", "PERCENT", "MBPS":
	case "GB":
		factor = 1024
	case "TB":
		factor = 1024 * 1024
	default:
		return 0, fmt.Errorf("unsupported unit for %s", name)
	}
	maxInt := int(^uint(0) >> 1)
	if value > maxInt/factor {
		return 0, fmt.Errorf("%s is too large", name)
	}
	return value * factor, nil
}

func formBoolDefault(r *http.Request, name string, fallback bool) bool {
	if _, ok := r.Form[name]; !ok {
		return fallback
	}
	return parseFormBool(r, name)
}

func formStringDefault(r *http.Request, name, fallback string) string {
	value := strings.TrimSpace(r.Form.Get(name))
	if value == "" {
		return fallback
	}
	return value
}

func normalizeFormList(values []string) []string {
	seen := make(map[string]bool)
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}

func (s *Server) parseCreateSubscriptionRequest(r *http.Request, owner auth.SessionUser) (types.CreateSubscriptionReq, error) {
	var customerID int64
	var newCustomer *types.CreateCustomerReq
	var err error
	if strings.TrimSpace(r.Form.Get("customer_mode")) == "new" {
		customer := parseCustomerRequest(r)
		newCustomer = &customer
	} else {
		customerID, err = parseFormInt64(r, "customer_id")
		if err != nil {
			return types.CreateSubscriptionReq{}, err
		}
	}
	planID, err := parseFormInt64(r, "plan_id")
	if err != nil {
		return types.CreateSubscriptionReq{}, err
	}
	subscriptionID, err := parseOptionalFormInt64(r, "subscription_id")
	if err != nil {
		return types.CreateSubscriptionReq{}, err
	}
	status := strings.TrimSpace(r.Form.Get("status"))
	if status == "" {
		status = "active"
	}
	return types.CreateSubscriptionReq{
		ID:               subscriptionID,
		CustomerID:       customerID,
		NewCustomer:      newCustomer,
		PlanID:           planID,
		SubscriptionName: strings.TrimSpace(r.Form.Get("subscription_name")),
		SystemUsername:   strings.ToLower(strings.TrimSpace(r.Form.Get("system_username"))),
		Status:           status,
		SyncMode:         strings.TrimSpace(r.Form.Get("sync_mode")),
	}, nil
}

func parseCustomerRequest(r *http.Request) types.CreateCustomerReq {
	return types.CreateCustomerReq{
		Email:       strings.TrimSpace(firstNonEmpty(r.Form.Get("customer_email"), r.Form.Get("email"))),
		DisplayName: strings.TrimSpace(firstNonEmpty(r.Form.Get("customer_name"), r.Form.Get("display_name"))),
		Company:     strings.TrimSpace(r.Form.Get("company")),
		Notes:       strings.TrimSpace(r.Form.Get("notes")),
		EnableLogin: parseFormBool(r, "enable_login"),
		Password:    r.Form.Get("password"),
	}
}

func parseOptionalOwnerID(r *http.Request, fallback int64) (int64, error) {
	value := strings.TrimSpace(r.Form.Get("owner_user_id"))
	if value == "" {
		value = strings.TrimSpace(r.Form.Get("customer_user_id"))
	}
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil || parsed <= 0 {
		return 0, errors.New("owner_user_id is required")
	}
	return parsed, nil
}

func parseFormInt64Default(r *http.Request, name string, fallback int64) int64 {
	raw := strings.TrimSpace(r.Form.Get(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}

func parseFormIntDefault(r *http.Request, name string, fallback int) int {
	raw := strings.TrimSpace(r.Form.Get(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < -1 {
		return fallback
	}
	return value
}

func parseFormInt64(r *http.Request, name string) (int64, error) {
	value, err := strconv.ParseInt(strings.TrimSpace(r.Form.Get(name)), 10, 64)
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s is required", name)
	}
	return value, nil
}

func parseFormInt64List(r *http.Request, name string) ([]int64, error) {
	values := r.Form[name]
	result := make([]int64, 0, len(values))
	seen := make(map[int64]struct{}, len(values))
	for _, raw := range values {
		value, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
		if err != nil || value <= 0 {
			return nil, fmt.Errorf("%s must contain positive integers", name)
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result, nil
}

func parseOptionalFormInt64(r *http.Request, name string) (int64, error) {
	raw := strings.TrimSpace(r.Form.Get(name))
	if raw == "" {
		return 0, nil
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer", name)
	}
	return value, nil
}

func parseFormInt(r *http.Request, name string) (int, error) {
	value, err := strconv.Atoi(strings.TrimSpace(r.Form.Get(name)))
	if err != nil || value < 0 {
		return 0, fmt.Errorf("%s must be a non-negative integer", name)
	}
	return value, nil
}

func parseFormIntAllowUnlimited(r *http.Request, name string) (int, error) {
	value, err := strconv.Atoi(strings.TrimSpace(r.Form.Get(name)))
	if err != nil || value < -1 {
		return 0, fmt.Errorf("%s must be -1 or a non-negative integer", name)
	}
	return value, nil
}

// parsePlanPrice reads the price as people write it, such as 19 or 19.50.
func parsePlanPrice(r *http.Request) (sql.NullInt64, error) {
	raw := strings.TrimSpace(r.Form.Get("price"))
	if raw == "" {
		return sql.NullInt64{}, nil
	}
	hundredths, ok := display.ParseAmount(raw)
	if !ok {
		return sql.NullInt64{}, &types.InputError{Field: "price", Message: "Enter the price as a number, such as 19 or 19.50."}
	}
	return sql.NullInt64{Int64: hundredths, Valid: true}, nil
}

func parseFormBool(r *http.Request, name string) bool {
	for _, raw := range r.Form[name] {
		value := strings.ToLower(strings.TrimSpace(raw))
		if value == "true" || value == "on" || value == "1" || value == "yes" {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func supportRedirectPath(r *http.Request, user auth.SessionUser, target string) string {
	target = deploymentGuideRedirect(r, user, target)
	if user.Role != auth.RoleAdmin {
		return target
	}
	customerID := parseFormInt64Default(r, "support_customer_id", 0)
	if customerID <= 0 {
		return target
	}
	parsed, err := url.Parse(target)
	if err != nil || !strings.HasPrefix(parsed.Path, "/") {
		return target
	}
	if !strings.HasPrefix(parsed.Path, "/sites/") && !strings.HasPrefix(parsed.Path, "/subscriptions/") {
		return target
	}
	parsed.Path = "/support/customers/" + strconv.FormatInt(customerID, 10) + parsed.Path
	return parsed.String()
}
