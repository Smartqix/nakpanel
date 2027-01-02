package web

import (
	"cmp"
	"slices"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

const acmeRenewalWindow = 30 * 24 * time.Hour

type certificateReview struct {
	Label, Tone, Guidance string
}

func reviewCertificate(item dashboard.Site, now time.Time) certificateReview {
	switch item.TLSStatus {
	case "pending", "issuing", "provisioning":
		return certificateReview{"Request in progress", "run", "Wait for the current request to finish. This page checks for a result automatically."}
	case "failed":
		if item.TLSIssuer == "custom" {
			return certificateReview{"Installation failed", "fail", "Review the last error. Verify the domain, private key and intermediate chain before uploading again."}
		}
		return certificateReview{"Request failed", "fail", "Review the last error before retrying. For ACME, check public DNS and HTTP access on port 80."}
	case "active":
	default:
		return certificateReview{"Not secured", "pend", "Point public DNS to this server and allow HTTP on port 80 for ACME, or upload a trusted certificate."}
	}
	if item.TLSExpiresAt.Valid && !item.TLSExpiresAt.Time.After(now) {
		return certificateReview{"Expired", "fail", "Replace the expired certificate and verify HTTPS before enabling redirects."}
	}
	if item.TLSIssuer == "local-self-signed" {
		return certificateReview{"Self-signed", "pend", "Browsers do not trust this local certificate by default. Replace it with ACME or a trusted certificate for public use."}
	}
	if !item.TLSExpiresAt.Valid {
		return certificateReview{"Expiry unknown", "pend", "Check the certificate served over HTTPS. Renewal scheduling requires a recorded expiry."}
	}
	remaining := item.TLSExpiresAt.Time.Sub(now)
	if item.TLSIssuer == "custom" {
		if remaining <= acmeRenewalWindow {
			return certificateReview{"Replacement due", "pend", "Upload a renewed certificate and its private key before expiry, or switch to ACME."}
		}
		return certificateReview{"Secured", "ok", "Upload a replacement before expiry. Nakpanel cannot renew a custom certificate automatically."}
	}
	if item.TLSIssuer != "acme" {
		return certificateReview{"Check issuer", "pend", "Verify the certificate served over HTTPS and its issuer before planning renewal."}
	}
	if remaining <= certificateExpiryWindow {
		return certificateReview{"Expires soon", "pend", "Check the renewal setting and public DNS now. Renew manually if automatic renewal has not succeeded."}
	}
	if remaining < acmeRenewalWindow {
		return certificateReview{"Renewal window", "pend", "Check the renewal setting below. Eligible ACME certificates are checked every six hours."}
	}
	return certificateReview{"Secured", "ok", "With automatic renewal enabled, Nakpanel checks eligible ACME certificates every six hours during the final 30 days."}
}

func certificateBlocker(item dashboard.Site, sub types.SubscriptionSummary, admin bool) string {
	switch {
	case !admin && !sub.AllowTLS:
		return "SSL/TLS management is disabled by this subscription."
	case removalBusy(item):
		return "Resolve the pending domain removal before managing certificates."
	case item.Status != "active" || item.DesiredStatus == "suspended" || sub.Status != "" && sub.Status != "active":
		return "Activate the website and subscription before managing certificates."
	case item.TLSStatus == "pending" || item.TLSStatus == "provisioning" || item.TLSStatus == "issuing":
		return "Certificate changes are paused while the request runs."
	}
	return ""
}

type certificateRow struct {
	Site       dashboard.Site
	Review     certificateReview
	CanIssue   bool
	Suspension string
}

func certificateRows(sites []dashboard.Site, subscriptions []types.SubscriptionSummary, user auth.SessionUser, now time.Time) []certificateRow {
	byID := make(map[int64]types.SubscriptionSummary, len(subscriptions))
	for _, sub := range subscriptions {
		byID[sub.ID] = sub
	}
	var rows []certificateRow
	for _, item := range sites {
		if item.Delivery.NoWebsite() {
			continue
		}
		sub := byID[item.SubscriptionID]
		row := certificateRow{Site: item, Review: reviewCertificate(item, now), CanIssue: certificateBlocker(item, sub, user.Role == auth.RoleAdmin) == ""}
		if sub.Status == "suspended" {
			row.Suspension = "Subscription suspended"
		} else if item.Status == "suspended" || item.DesiredStatus == "suspended" {
			row.Suspension = "Website suspended"
		}
		rows = append(rows, row)
	}
	rank := map[string]int{"fail": 0, "pend": 1, "run": 2, "ok": 3}
	slices.SortFunc(rows, func(a, b certificateRow) int {
		if (a.Suspension == "") != (b.Suspension == "") {
			if a.Suspension == "" {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(rank[a.Review.Tone], rank[b.Review.Tone]), a.Site.TLSExpiresAt.Time.Compare(b.Site.TLSExpiresAt.Time), cmp.Compare(a.Site.Domain, b.Site.Domain))
	})
	return rows
}

func (row certificateRow) filterStatus() string {
	if row.Suspension != "" {
		return "Suspended"
	}
	return row.Review.Label
}

func certificateStatusOptions(rows []certificateRow) []listOption {
	values := make([]string, 0, len(rows))
	for _, row := range rows {
		values = append(values, row.filterStatus())
	}
	return presentOptions(values, sameLabel)
}

func canIssueAnyCertificate(rows []certificateRow) bool {
	return slices.ContainsFunc(rows, func(row certificateRow) bool { return row.CanIssue })
}

func certificateIssuerLabel(issuer string) string {
	switch issuer {
	case "acme":
		return "ACME"
	case "local-self-signed":
		return "Self-signed"
	case "custom":
		return "Custom"
	default:
		return displayFallback(issuer, "Not issued")
	}
}
