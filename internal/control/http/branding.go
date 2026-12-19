package panelhttp

import (
	"net/http"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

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
	result, e := s.securityDB.ExecContext(r.Context(), "UPDATE reseller_accounts SET panel_brand=$1,panel_theme=$4,updated_at=now() WHERE id=$2 AND panel_brand=$3 AND panel_theme=$5", brand, id, r.PostForm.Get("previous"), theme, previousTheme)
	if e != nil {
		http.Error(w, "Could not save branding.", 500)
		return
	}
	if n, e := result.RowsAffected(); e != nil || n != 1 {
		http.Error(w, "Reseller changed. Refresh before saving.", 409)
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "reseller.brand_updated", "reseller", id, map[string]any{"custom": brand != "", "theme": theme})
	redirectAfterPost(w, r, "/resellers/"+strconv.FormatInt(id, 10)+"?notice=brand-saved")
}
