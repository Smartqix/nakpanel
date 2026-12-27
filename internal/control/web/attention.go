package web

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/failure"
	"github.com/nakroteck/nakpanel/internal/types"
)

// Severity ranks how urgently an operator must look at something. The panel
// renders one vocabulary everywhere: a raw machine state never reaches the UI.
type Severity int

const (
	SeverityNone Severity = iota
	SeverityInfo
	SeverityWarning
	SeverityCritical
)

func (s Severity) Label() string {
	switch s {
	case SeverityCritical:
		return "Critical"
	case SeverityWarning:
		return "Warning"
	case SeverityInfo:
		return "info"
	default:
		return ""
	}
}

// Class maps a severity onto the shipped status tokens so pills, dots and
// borders never invent their own colours.
func (s Severity) Class() string {
	switch s {
	case SeverityCritical:
		return "fail"
	case SeverityWarning:
		return "pend"
	case SeverityInfo:
		return "run"
	default:
		return "ok"
	}
}

// certificateExpiryWindow is how far ahead an expiring certificate starts
// asking for attention. Two weeks leaves room for a failed renewal to be
// noticed and retried before the site starts serving a broken chain.
const certificateExpiryWindow = 14 * 24 * time.Hour

// SiteIssue is one concrete problem with a hosted domain, phrased for an
// operator and carrying the action that resolves it.
type SiteIssue struct {
	Severity Severity
	Title    string
	Detail   string
	Action   string
	ActionTo string
}

// SiteHealth summarises every problem the panel already knows about a site.
// The fields it reads are loaded for the dashboard anyway, so building this
// costs no extra queries.
type SiteHealth struct {
	Severity Severity
	Summary  string
	Issues   []SiteIssue
}

// NeedsAttention reports whether the site should be flagged in lists and in
// the navigation badge.
func (h SiteHealth) NeedsAttention() bool { return h.Severity >= SeverityWarning }

func failureSentence(kind, raw string) string {
	cause := failure.Explain(kind, raw)
	return cause.Title + ". " + cause.Next
}

// siteHealth correlates the error fields that are otherwise scattered across
// six different tabs (convergence, TLS, provisioning) into one verdict.
func siteHealth(site dashboard.Site, now time.Time) SiteHealth {
	health := SiteHealth{}
	add := func(issue SiteIssue) {
		health.Issues = append(health.Issues, issue)
		if issue.Severity > health.Severity {
			health.Severity = issue.Severity
			health.Summary = issue.Title
		}
	}

	sitePath := fmt.Sprintf("/sites/%d", site.ID)

	if strings.TrimSpace(site.LastError) != "" {
		add(SiteIssue{
			Severity: SeverityCritical,
			Title:    "Setup did not finish",
			Detail:   failureSentence("create_site", site.LastError),
			Action:   "Open website",
			ActionTo: sitePath,
		})
	}
	if strings.TrimSpace(site.SettingsError) != "" || site.SettingsStatus == "failed" {
		add(SiteIssue{
			Severity: SeverityCritical,
			Title:    "Your latest settings were not applied",
			Detail:   failureSentence("hosting", site.SettingsError),
			Action:   "Review settings",
			ActionTo: sitePath + "?tab=hosting",
		})
	}
	if strings.TrimSpace(site.TLSLastError) != "" {
		add(SiteIssue{
			Severity: SeverityCritical,
			Title:    "Certificate could not be issued",
			Detail:   failureSentence("tls", site.TLSLastError),
			Action:   "Open SSL/TLS",
			ActionTo: sitePath + "?tab=ssl",
		})
	}

	switch {
	case site.TLSExpiresAt.Valid && site.TLSExpiresAt.Time.Before(now):
		add(SiteIssue{
			Severity: SeverityCritical,
			Title:    "Certificate has expired",
			Detail:   "Visitors see a browser warning until a new certificate is issued.",
			Action:   "Issue certificate",
			ActionTo: sitePath + "?tab=ssl",
		})
	case site.TLSExpiresAt.Valid && site.TLSExpiresAt.Time.Sub(now) <= certificateExpiryWindow:
		days := int(site.TLSExpiresAt.Time.Sub(now).Hours() / 24)
		detail := fmt.Sprintf("Expires in %d days.", days)
		if days <= 1 {
			detail = "Expires within a day."
		}
		if !site.TLSAutoRenew {
			detail += " Automatic renewal is off."
		}
		add(SiteIssue{
			Severity: SeverityWarning,
			Title:    "Certificate expiring",
			Detail:   detail,
			Action:   "Review certificate",
			ActionTo: sitePath + "?tab=ssl",
		})
	}

	sort.SliceStable(health.Issues, func(i, j int) bool {
		return health.Issues[i].Severity > health.Issues[j].Severity
	})
	return health
}

// SiteHealthMap indexes health by site id so a list can render a health column
// without recomputing per row.
type SiteHealthMap map[int64]SiteHealth

// AttentionItem is one row of the "needs attention" surface. Duplicates are
// collapsed into a single item carrying its occurrence count, so fourteen
// identical warnings can never bury one critical failure.
type AttentionItem struct {
	Severity    Severity
	Title       string
	Detail      string
	Count       int
	Action      string
	ActionTo    string
	Secondary   string
	SecondaryTo string
}

// Occurrences renders the grouped-count suffix, empty when there is only one.
func (i AttentionItem) Occurrences() string {
	if i.Count <= 1 {
		return ""
	}
	return fmt.Sprintf("%d occurrences", i.Count)
}

// Attention is the panel-wide answer to "what needs me right now".
type Attention struct {
	Items    []AttentionItem
	Critical int
	Warning  int
	// Unknown is set when the status check itself failed. Silence is then not
	// good news, so the panel must not claim that all is well.
	Unknown bool
	// Customer limits the wording to the reader's own websites.
	Customer bool
}

func (a Attention) Total() int { return a.Critical + a.Warning }

// --- template-facing helpers -------------------------------------------------
// These recompute from slices the dashboard has already loaded; the panel does
// a full data load per navigation anyway, so the cost is noise.

// siteHealthOf is the per-row entry point: the caller already holds the site,
// so a list renders its health column without a lookup.
func siteHealthOf(site dashboard.Site) SiteHealth { return siteHealth(site, time.Now()) }

// attentionHealthClass drives the server dot in the rail header. It must not
// claim health while a critical item is open.
func attentionHealthClass(a Attention) string {
	switch {
	case a.Critical > 0:
		return "np-side-health-fail"
	case a.Warning > 0:
		return "np-side-health-pend"
	case a.Unknown:
		return "np-side-health-unknown"
	default:
		return "np-side-health-ok"
	}
}

func attentionHealthLabel(a Attention) string {
	var label string
	switch {
	case a.Critical > 0 && a.Warning > 0:
		label = pluralCount(a.Critical, "critical problem") + ", " + pluralCount(a.Warning, "warning")
	case a.Critical > 0:
		label = pluralCount(a.Critical, "critical problem")
	case a.Warning > 0:
		label = pluralCount(a.Warning, "warning")
	case a.Unknown:
		return "Status unknown. The last check did not finish."
	case a.Customer:
		return "No problems found with your websites"
	default:
		return "No problems found"
	}
	if a.Unknown {
		label += ". The last check did not finish, so there may be more."
	}
	return label
}

func attentionHealthShortLabel(a Attention) string {
	switch {
	case a.Critical > 0:
		return fmt.Sprintf("%d critical", a.Critical)
	case a.Warning > 0:
		return pluralCount(a.Warning, "warning")
	case a.Unknown:
		return "Unknown"
	default:
		return "No problems"
	}
}

func pluralCount(count int, noun string) string { return countNoun(count, noun, noun+"s") }

// --- capacity ---------------------------------------------------------------

// CapacityItem is the tightest limit of a subscription that is nearly or fully
// used.
type CapacityItem struct {
	SubscriptionID int64
	Name           string
	PlanName       string
	Row            limitRow
	Severity       Severity
}

// capacityPressure lists subscriptions close to any plan limit, worst first. It
// reads the same rows as the usage panels, so Home and the subscription page
// always agree, including on disk, traffic and mailboxes.
func capacityPressure(subscriptions []types.SubscriptionSummary, data dashboard.Data) []CapacityItem {
	var items []CapacityItem
	for _, subscription := range subscriptions {
		var worst limitRow
		for _, row := range subscriptionLimitRows(subscription, data) {
			// A plan for one website with one website is a plan doing its job.
			if row.Used == "1" && row.Limit == "1" {
				continue
			}
			if row.Severity > worst.Severity {
				worst = row
			}
		}
		if worst.Severity == 0 {
			continue
		}
		severity := SeverityWarning
		if worst.Tone == limitToneOver {
			severity = SeverityCritical
		}
		items = append(items, CapacityItem{SubscriptionID: subscription.ID, Name: subscription.SubscriptionName, PlanName: subscription.PlanName, Row: worst, Severity: severity})
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Row.Severity > items[j].Row.Severity })
	return items
}

// recentSites returns the newest websites for Home, newest first.
func recentSites(sites []dashboard.Site) []dashboard.Site {
	const homeSiteLimit = 6
	newest := append([]dashboard.Site(nil), sites...)
	sort.SliceStable(newest, func(i, j int) bool { return newest[i].ID > newest[j].ID })
	if len(newest) > homeSiteLimit {
		newest = newest[:homeSiteLimit]
	}
	return newest
}

// --- list-report helpers -----------------------------------------------------

// healthFilterValue is the row attribute the client-side filter matches on.
func healthFilterValue(h SiteHealth) string {
	if h.NeedsAttention() {
		return "attention"
	}
	return "healthy"
}

func siteSubscriptionName(subscriptions []types.SubscriptionSummary, site dashboard.Site) string {
	for _, subscription := range subscriptions {
		if subscription.ID == site.SubscriptionID {
			return subscription.SubscriptionName
		}
	}
	return "—"
}

// TLSSummary describes certificate condition for a list cell.
type TLSSummary struct {
	Label  string
	Detail string
	Class  string
}
