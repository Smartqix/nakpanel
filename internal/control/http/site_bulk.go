package panelhttp

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/types"
)

const maxBulkSites = 100

// handleBulkSites runs one action on every selected website. Each website keeps
// its own permission, plan and state checks, so one refusal never stops the rest.
func (s *Server) handleBulkSites(w http.ResponseWriter, r *http.Request) {
	user, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	if err := r.ParseForm(); err != nil {
		formFailure(w, r, "The form could not be read. Reload the page and try again.")
		return
	}
	ids, err := parseFormIDs(r, "site_id")
	if err != nil {
		formFailure(w, r, "Select at least one website.")
		return
	}
	if len(ids) > maxBulkSites {
		formFailure(w, r, fmt.Sprintf("Select up to %d websites at a time.", maxBulkSites))
		return
	}
	action, version := r.Form.Get("action"), strings.TrimSpace(r.Form.Get("php_version"))
	switch action {
	case "active", "suspended":
	case "backup":
		if s.phase6 == nil {
			http.Error(w, "Backups are not configured", http.StatusServiceUnavailable)
			return
		}
	case "php":
		if version == "" {
			formFailure(w, r, "Choose a PHP version first.")
			return
		}
	default:
		formFailure(w, r, "Choose an action for the selected websites.")
		return
	}
	if action != "backup" && s.domains == nil {
		http.Error(w, "Website settings are not configured", http.StatusServiceUnavailable)
		return
	}
	data, err := s.loadDashboardSections(r.Context(), user, dashboard.LoadSites)
	if err != nil {
		http.Error(w, "Could not load websites", http.StatusInternalServerError)
		return
	}
	sites := make(map[int64]dashboard.Site, len(data.Sites))
	for _, item := range data.Sites {
		sites[item.ID] = item
	}
	support := parseFormInt64Default(r, "support_customer_id", 0)
	for _, id := range ids {
		item, visible := sites[id]
		if !visible || support > 0 && item.CustomerID != support {
			formFailure(w, r, "One of the selected websites is no longer in this list, so nothing was changed. Reload the page and select them again.")
			return
		}
	}
	var done int
	var refused []string
	for _, id := range ids {
		item := sites[id]
		if err := s.bulkSiteAction(r.Context(), user, item, action, version); err != nil {
			refused = append(refused, item.Domain+": "+siteRefusal(err))
			continue
		}
		done++
		s.recordAudit(r.Context(), user, item.CustomerID, item.SubscriptionID, "site.bulk_"+action, "site", item.ID, map[string]any{"domain": item.Domain})
	}
	if len(refused) > 0 {
		formFailure(w, r, fmt.Sprintf("%d of %d websites changed. Not changed: %s", done, len(ids), strings.Join(refused, " ")))
		return
	}
	notice := "sites-updating"
	if action == "backup" {
		notice = "sites-backing-up"
	}
	target := "/sites?notice=" + notice
	if user.Role == auth.RoleAdmin && support > 0 {
		target = "/support/customers/" + strconv.FormatInt(support, 10) + target
	}
	redirectAfterPost(w, r, target)
}

func (s *Server) bulkSiteAction(ctx context.Context, user auth.SessionUser, item dashboard.Site, action, version string) error {
	if action == "backup" {
		_, err := s.phase6.CreateBackupFor(ctx, user, user.ID, types.CreateBackupReq{SubscriptionID: item.SubscriptionID, Domain: item.Domain})
		return err
	}
	req := types.UpdateSiteSettingsReq{SiteID: item.ID, Section: "hosting", PreserveHTTPSRedirect: true}
	if action == "php" {
		req.PreserveStatus, req.DesiredPHPVersion = true, version
	} else {
		req.DesiredStatus = action
	}
	return s.domains.UpdateSiteSettings(ctx, user, req)
}

func siteRefusal(err error) string {
	if refusedAccess(err) {
		return "You cannot change this website."
	}
	_, message := explainFormError("This website could not be changed", err)
	return message
}
