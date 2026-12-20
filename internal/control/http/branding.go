package panelhttp

import (
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/nakroteck/nakpanel/internal/control/operations"
	"github.com/nakroteck/nakpanel/internal/types"
)

func (s *Server) savePanelBrand(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	id, err := parsePositivePathID(r, "id")
	if err != nil || s.securityDB == nil || r.ParseForm() != nil || len(r.PostForm["brand"]) != 1 || len(r.PostForm["previous"]) != 1 || len(r.PostForm["theme"]) != 1 || len(r.PostForm["previous_theme"]) != 1 {
		http.Error(w, "Cannot identify reseller branding.", 400)
		return
	}
	theme, previousTheme := r.PostForm.Get("theme"), r.PostForm.Get("previous_theme")
	if !types.ValidPanelTheme(theme) || !types.ValidPanelTheme(previousTheme) {
		http.Error(w, "Choose one of the available panel themes.", http.StatusBadRequest)
		return
	}
	brand := strings.TrimSpace(r.PostForm.Get("brand"))
	if utf8.RuneCountInString(brand) > 48 || !utf8.ValidString(brand) || strings.IndexFunc(brand, func(c rune) bool {
		return unicode.IsControl(c) || unicode.Is(unicode.Cf, c) || unicode.Is(unicode.Zl, c) || unicode.Is(unicode.Zp, c)
	}) >= 0 {
		formFailure(w, r, "Use a single line of up to 48 characters.")
		return
	}
	for _, key := range []string{"notification_host", "notification_from", "previous_host", "previous_from"} {
		if len(r.PostForm[key]) > 1 {
			http.Error(w, "Use one notification identity.", 400)
			return
		}
	}
	host, from := strings.ToLower(strings.TrimSpace(r.PostForm.Get("notification_host"))), strings.ToLower(strings.TrimSpace(r.PostForm.Get("notification_from")))
	if !operations.ApprovedNotificationIdentity(id, host, from) {
		http.Error(w, "Use a hostname and sender approved for this reseller, or clear both fields.", 400)
		return
	}
	result, e := s.securityDB.ExecContext(r.Context(), "UPDATE reseller_accounts SET panel_brand=$1,panel_theme=$4,notification_host=$6,notification_from=$7,updated_at=now() WHERE id=$2 AND panel_brand=$3 AND panel_theme=$5 AND notification_host=$8 AND notification_from=$9", brand, id, r.PostForm.Get("previous"), theme, previousTheme, host, from, r.PostForm.Get("previous_host"), r.PostForm.Get("previous_from"))
	if e != nil {
		http.Error(w, "Could not save branding.", 500)
		return
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		http.Error(w, "Reseller changed. Refresh before saving.", 409)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "reseller.brand_updated", "reseller", id, map[string]any{"custom": brand != "", "theme": theme, "custom_notifications": host != ""})
	redirectAfterPost(w, r, "/resellers/"+strconv.FormatInt(id, 10)+"?notice=brand-saved")
}
