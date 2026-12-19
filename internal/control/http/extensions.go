package panelhttp

import (
	"github.com/nakroteck/nakpanel/internal/control/integrations"
	"net/http"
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
	for _, p := range integrations.Catalog() {
		if name != p.ID+".zip" {
			continue
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="nakpanel-`+p.ID+"-"+p.Version+`.zip"`)
		_, _ = w.Write(p.Archive())
		return
	}
	http.NotFound(w, r)
}
