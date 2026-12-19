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
