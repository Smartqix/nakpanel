package web

import (
	"strconv"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/operations"
	"github.com/nakroteck/nakpanel/internal/types"
)

// ServerSetup is what a new server still needs before it can host customers.
// Each answer is read from the saved settings, so a step ticks itself off.
type ServerSetup struct {
	Nameservers       bool
	MailHostname      bool
	BackupDestination bool
}

type setupStep struct {
	Title  string
	Detail string
	Action string
	URL    string
	Done   bool
}

// setupSteps lists the first jobs for this role. Home drops the list once every
// step is done.
func setupSteps(user auth.SessionUser, data dashboard.Data, actions DashboardActions, view WorkspaceView) []setupStep {
	sites := sitesForCustomer(data.Sites, view.SupportCustomerID)
	if user.Role == auth.RoleClient || view.SupportCustomerID > 0 {
		return customerSetupSteps(sites, data, actions, view)
	}
	steps := []setupStep{
		{"Create a service plan", "A plan sets how much space, traffic and mail a customer gets.", "Create plan", "/service-plans/new", len(data.Plans) > 0},
		{"Add your first customer", "The same form creates their hosting and, if you like, their first website.", "Add customer", newCustomerPath, len(data.Customers) > 0},
	}
	if user.Role == auth.RoleReseller {
		return append(steps, setupStep{"Add a website", "Choose one of your customers' subscriptions and enter the domain.", "Add website", siteCreateBasePath(view), len(sites) > 0})
	}
	if view.Setup != nil {
		steps = append(steps,
			setupStep{"Set your nameservers", "Customers point their domains at these two names.", "Set nameservers", "/tools-settings/dns", view.Setup.Nameservers},
			setupStep{"Set the mail server name", "Other mail servers check this name before they accept your customers' mail.", "Set up mail", "/tools-settings/mail-server", view.Setup.MailHostname},
			setupStep{"Choose where server backups go", "Keep a copy away from this server, so a failed disk is not the end.", "Set up backups", "/tools-settings/backups", view.Setup.BackupDestination},
		)
	}
	return steps
}

func customerSetupSteps(sites []dashboard.Site, data dashboard.Data, actions DashboardActions, view WorkspaceView) []setupStep {
	subscriptions := subscriptionsForCustomer(data.Subscriptions, view.SupportCustomerID)
	if len(subscriptions) == 0 {
		return nil // Nothing can start without a subscription; Home says who to ask.
	}
	site, hosted := firstHostedSite(sites)
	if !hosted && len(sites) > 0 {
		return nil // Only DNS, mail or redirect domains: there is no website to set up.
	}
	subscription, domain := subscriptions[0], "your domain"
	if hosted {
		subscription, _ = subscriptionForSite(data.Subscriptions, site)
		domain = site.Domain
	}
	// Later steps stay visible before the website exists, without a link.
	tool := func(key string) string {
		if !hosted {
			return ""
		}
		return domainToolURL(site.ID, key, view)
	}
	secure := site.TLSStatus == "active"
	steps := []setupStep{
		{"Add your website", "Enter your domain and choose WordPress, PHP or your own files.", "Add website", siteCreateBasePath(view), hosted},
	}
	// A certificate is only issued once the domain reaches this server, so an
	// active one proves the DNS step too. Without SSL in the plan nothing can
	// prove it, and the step would stay open for ever.
	if subscription.AllowTLS || !hosted {
		steps = append(steps, setupStep{"Point " + domain + " here", "At the company where you bought the domain, use the nameservers or address shown in DNS.", "Open DNS", tool("dns"), secure})
	}
	if subscription.AllowTLS {
		steps = append(steps, setupStep{"Turn on SSL", "A free certificate gives visitors a secure https address. The domain must point here first.", "Get certificate", tool("ssl"), secure})
	}
	if limit := subscriptionMailboxLimit(subscription, data.SubscriptionServices.Accounts); limit != 0 {
		steps = append(steps, setupStep{"Create a mailbox", "Use an address at your own domain, such as hello@example.com.", "Set up mail", tool("mail"), subscriptionMailboxesUsed(subscription, data) > 0})
	}
	return steps
}

func firstHostedSite(sites []dashboard.Site) (dashboard.Site, bool) {
	var first dashboard.Site
	for _, site := range sites {
		if site.ParentSiteID == 0 && site.Delivery.Mode != "alias" && !site.Delivery.NoWebsite() && !site.Delivery.Redirect() && (first.ID == 0 || site.ID < first.ID) {
			first = site
		}
	}
	return first, first.ID > 0
}

func setupLeft(steps []setupStep) int {
	left := 0
	for _, step := range steps {
		if !step.Done {
			left++
		}
	}
	return left
}

func setupProgress(steps []setupStep) string {
	return strconv.Itoa(len(steps)-setupLeft(steps)) + " of " + strconv.Itoa(len(steps)) + " done"
}

// newCustomerPath opens the one form that creates a customer with their hosting.
const newCustomerPath = "/subscriptions/new?customer_mode=new"

func homeIntro(user auth.SessionUser, view WorkspaceView) string {
	switch {
	case user.Role == auth.RoleClient || view.SupportCustomerID > 0:
		return "Your websites, and anything that needs you."
	case user.Role == auth.RoleReseller:
		return "Your customers' hosting, and what is left to sell."
	default:
		return "What needs you, how the server is doing, and what is running."
	}
}

// The dashboard includes website and plan warnings that Activity does not track.
func attentionPath(a Attention, view WorkspaceView) string {
	if a.Total() > 0 {
		return withSubscription(workspacePath(view, "/dashboard"), view.SelectedSubscription) + "#home-attention"
	}
	return operationsPath(view, "issues")
}

// homeTasks is work that is running now or ended badly. Finished work belongs in
// Activity.
func homeTasks(page operations.Page) []operations.Operation {
	var tasks []operations.Operation
	for _, task := range page.Tasks {
		if task.State != operations.StateSucceeded && task.State != operations.StateCancelled {
			tasks = append(tasks, task)
		}
	}
	return tasks
}

// homeCount is one plain total that opens the page behind it.
type homeCount struct {
	One, Many string
	Value     int
	URL       string
}

func (c homeCount) label() string {
	if c.Value == 1 {
		return c.One
	}
	return c.Many
}

func homeCounts(user auth.SessionUser, data dashboard.Data, view WorkspaceView) []homeCount {
	counts := []homeCount{}
	provider := user.Role != auth.RoleClient && view.SupportCustomerID == 0
	if provider {
		counts = append(counts, homeCount{"Customer", "Customers", len(data.Customers), "/customers"})
	}
	counts = append(counts,
		homeCount{"Website", "Websites", len(sitesForCustomer(data.Sites, view.SupportCustomerID)), workspacePath(view, "/sites")},
		homeCount{"Database", "Databases", len(databasesForCustomer(data.Databases, view.SupportCustomerID)), workspacePath(view, "/databases")},
	)
	if provider {
		return append(counts, homeCount{"Subscription", "Subscriptions", len(data.Subscriptions), "/subscriptions"})
	}
	backups := 0
	for _, subscription := range subscriptionsForCustomer(data.Subscriptions, view.SupportCustomerID) {
		backups += subscription.BackupsUsed
	}
	return append(counts, homeCount{"Backup", "Backups", backups, workspacePath(view, "/backups")})
}

// allowanceRow compares what a reseller may sell with what is already promised
// to customers and what those customers really use.
type allowanceRow struct {
	Label     string
	Used      string
	Committed string
	Left      string
	Limit     string
	Percent   int
	HasBar    bool
	Tone      string
}

func resellerAllowance(plan types.ResellerPlan, data dashboard.Data) []allowanceRow {
	var active []types.SubscriptionSummary
	for _, subscription := range data.Subscriptions {
		if subscription.Status == "active" {
			active = append(active, subscription)
		}
	}
	sum := func(value func(types.SubscriptionSummary) int) (total int, unlimited bool) {
		for _, subscription := range active {
			if amount := value(subscription); amount < 0 {
				unlimited = true
			} else {
				total += amount
			}
		}
		return total, unlimited
	}
	row := func(label string, limit int, used string, committed int, unlimited bool, format func(int) string) allowanceRow {
		item := allowanceRow{Label: label, Used: used, Committed: format(committed), Limit: "Unlimited", Left: "Unlimited"}
		if unlimited {
			item.Committed = "Unlimited"
		}
		if limit >= 0 {
			item.Limit, item.Left, item.HasBar = format(limit), format(max(0, limit-committed)), true
			item.Percent = percentOf(committed, limit)
			switch {
			case committed > limit || unlimited:
				item.Tone, item.Left, item.Percent = limitToneOver, format(0), 100
			case item.Percent >= 80:
				item.Tone = limitToneFull
			}
		}
		return item
	}
	count := func(label string, limit int, committed func(types.SubscriptionSummary) int, used func(types.SubscriptionSummary) int) allowanceRow {
		promised, unlimited := sum(committed)
		inUse, _ := sum(used)
		return row(label, limit, strconv.Itoa(inUse), promised, unlimited, strconv.Itoa)
	}
	size := func(label string, limit int, committed func(types.SubscriptionSummary) int, used func(types.SubscriptionSummary) int64) allowanceRow {
		promised, unlimited := sum(committed)
		var inUse int64
		for _, subscription := range active {
			inUse += used(subscription)
		}
		return row(label, limit, formatBytes(inUse), promised, unlimited, formatPlanLimitMB)
	}
	accounts := data.SubscriptionServices.Accounts
	return []allowanceRow{
		row("Customers", plan.MaxCustomers, strconv.Itoa(len(data.Customers)), len(data.Customers), false, strconv.Itoa),
		row("Subscriptions", plan.MaxSubscriptions, strconv.Itoa(len(active)), len(active), false, strconv.Itoa),
		size("Disk", plan.DiskMB, func(s types.SubscriptionSummary) int { return s.DiskMB }, func(s types.SubscriptionSummary) int64 { return subscriptionDiskUsedBytes(s, data) }),
		size("Monthly traffic", plan.BandwidthMB, func(s types.SubscriptionSummary) int { return s.BandwidthMB }, func(s types.SubscriptionSummary) int64 { return subscriptionTrafficUsedBytes(s, data) }),
		count("Websites", plan.MaxSites, func(s types.SubscriptionSummary) int { return s.MaxSites }, func(s types.SubscriptionSummary) int { return s.DomainsUsed }),
		count("Databases", plan.MaxDatabases, func(s types.SubscriptionSummary) int { return s.MaxDatabases }, func(s types.SubscriptionSummary) int { return s.DatabasesUsed }),
		count("Mailboxes", plan.MaxMailboxes, func(s types.SubscriptionSummary) int { return subscriptionMailboxLimit(s, accounts) }, func(s types.SubscriptionSummary) int { return subscriptionMailboxesUsed(s, data) }),
		count("Subdomains", plan.MaxSubdomains, func(s types.SubscriptionSummary) int { return s.MaxSubdomains }, func(s types.SubscriptionSummary) int { return s.SubdomainsUsed }),
		count("Domain aliases", plan.MaxDomainAliases, func(s types.SubscriptionSummary) int { return s.MaxDomainAliases }, func(s types.SubscriptionSummary) int { return subscriptionAliasCount(s, data.Sites) }),
		count("FTP accounts", plan.MaxFTPAccounts, func(s types.SubscriptionSummary) int { return subscriptionFTPLimit(s, accounts) }, func(s types.SubscriptionSummary) int { return subscriptionFTPUsed(s, data) }),
		count("Backups", plan.MaxBackups, func(s types.SubscriptionSummary) int { return s.MaxBackups }, func(s types.SubscriptionSummary) int { return s.BackupsUsed }),
		size("Backup storage", plan.BackupStorageMB, func(s types.SubscriptionSummary) int { return s.BackupStorageMB }, func(s types.SubscriptionSummary) int64 { return s.BackupBytesUsed }),
	}
}

// homeAllowance keeps the rows a reseller sells by, plus any other row that is
// nearly used up.
func homeAllowance(rows []allowanceRow) []allowanceRow {
	var kept []allowanceRow
	for index, row := range rows {
		if index < 7 || row.Tone != "" {
			kept = append(kept, row)
		}
	}
	return kept
}

// siteRowTools are the tools people open most, then any extra ones, limited to
// what this website supports.
func siteRowTools(site dashboard.Site, actions DashboardActions, extra []string) []string {
	supported := map[string]bool{}
	for _, group := range domainToolsFor(site.Delivery, actions.CanUseFileManager) {
		for _, tool := range group.Tools {
			supported[tool.Key] = true
		}
	}
	var tools []string
	for _, tool := range append([]string{"files", "databases", "mail"}, extra...) {
		if supported[tool] {
			tools = append(tools, tool)
		}
	}
	return tools
}

func siteRowDetail(site dashboard.Site, sites []dashboard.Site) string {
	kind := "PHP " + displayFallback(site.PHPVersion, "not set")
	if site.Delivery.Mode != "" {
		kind = deliveryLabel(site.Delivery)
	}
	if parent := parentDomain(sites, site); parent != "" {
		return "Subdomain of " + parent + " · " + kind
	}
	return kind
}

func pulseMemoryLabel(inventory *types.ServerInventory) string {
	if inventory == nil || inventory.Memory.TotalBytes <= 0 {
		return "Unavailable"
	}
	return strconv.Itoa(pulseMemoryPercent(inventory)) + "%"
}

func pulseMemoryDetail(inventory *types.ServerInventory) string {
	if inventory == nil || inventory.Memory.TotalBytes <= 0 {
		return ""
	}
	return formatBytes(inventory.Memory.TotalBytes-inventory.Memory.AvailableBytes) + " of " + formatBytes(inventory.Memory.TotalBytes)
}

func pulseDiskLabel(inventory *types.ServerInventory) string {
	if disk, ok := pulseRootFilesystem(inventory); !ok || disk.TotalBytes <= 0 {
		return "Unavailable"
	}
	return strconv.Itoa(pulseDiskPercent(inventory)) + "%"
}

func pulseDiskDetail(inventory *types.ServerInventory) string {
	disk, ok := pulseRootFilesystem(inventory)
	if !ok || disk.TotalBytes <= 0 {
		return ""
	}
	return formatBytes(disk.TotalBytes-disk.AvailableBytes) + " of " + formatBytes(disk.TotalBytes)
}

func pulseUptimeLabel(inventory *types.ServerInventory) string {
	if inventory == nil {
		return "Unknown"
	}
	return formatUptime(inventory.UptimeSeconds)
}

// storedBackups leaves out backups that failed or are still being made.
func storedBackups(backups []dashboard.Backup) int {
	stored := 0
	for _, backup := range backups {
		if backup.Status == "active" {
			stored++
		}
	}
	return stored
}
