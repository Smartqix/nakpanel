package panelhttp

import (
	"github.com/nakroteck/nakpanel/internal/control/integrations"
	"net/http"
	"strings"
)

func (s *Server) downloadExtension(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	name := r.PathValue("filename")
	if name == "openapi.json" {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="openapi.json"`)
		_, _ = w.Write(integrations.OpenAPI())
		return
	}
	packages := integrations.Catalog()
	if strings.HasPrefix(name, "partner-") {
		external := integrations.ExternalCatalog()
		if external.Paused {
			writeSPAError(w, http.StatusServiceUnavailable, "Third-party downloads are paused by an administrator.")
			return
		}
		if external.Unavailable {
			writeSPAError(w, http.StatusServiceUnavailable, "The publisher catalog failed verification. Ask the server administrator to review the signed files.")
			return
		}
		packages = external.Packages
	}
	for _, p := range packages {
		if name != p.ID+".zip" {
			continue
		}
		w.Header().Set("Content-Type", "application/zip")
		filename := p.ID
		if !strings.HasPrefix(name, "partner-") {
			filename = "nakpanel-" + p.ID
		}
		w.Header().Set("Content-Disposition", `attachment; filename="`+filename+"-"+p.Version+`.zip"`)
		_, _ = w.Write(p.Archive())
		return
	}
	http.NotFound(w, r)
}

func (s *Server) setIntegrationPreference(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	const base = "/tools-settings/extensions"
	if r.ParseForm() != nil || len(r.PostForm["preference"]) != 1 {
		http.Error(w, "Invalid integration preference", http.StatusBadRequest)
		return
	}
	value := r.PostForm.Get("preference")
	if err := integrations.SetIntegrationPreference(value); err != nil {
		redirectFormError(w, r, base, "Could not save this preference. Review the integration state directory and retry.")
		return
	}
	s.recordAudit(r.Context(), actor, 0, 0, "integrations.preference_updated", "server", 0, map[string]any{"preference": value})
	http.Redirect(w, r, base+"?notice=integration-saved", http.StatusSeeOther)
}
