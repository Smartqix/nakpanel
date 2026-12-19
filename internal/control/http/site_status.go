package panelhttp

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/workspace"
)

type siteStatusReader interface {
	ReadSiteStatus(context.Context, auth.SessionUser, int64) (workspace.SiteStatus, error)
}

func (s *Server) handleSiteStatus(w http.ResponseWriter, r *http.Request) {
	fail := func(status int) {
		writeSPAJSON(w, status, map[string]any{"status": status, "error": http.StatusText(status)})
	}
	if r.Header.Get("Authorization") != "" {
		fail(http.StatusUnauthorized)
		return
	}
	actor, ok := s.currentUser(w, r, func() { fail(http.StatusUnauthorized) })
	if !ok {
		return
	}
	id, err := parsePositivePathID(r, "id")
	if err != nil || strconv.FormatInt(id, 10) != r.PathValue("id") || !actor.Role.Valid() || actor.ID <= 0 {
		fail(http.StatusNotFound)
		return
	}
	if r.URL.RawQuery != "" {
		fail(http.StatusBadRequest)
		return
	}
	reader, ok := s.workspace.(siteStatusReader)
	if !ok {
		fail(http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	data, err := reader.ReadSiteStatus(ctx, actor, id)
	switch {
	case errors.Is(err, workspace.ErrNotFound):
		fail(http.StatusNotFound)
	case err != nil:
		fail(http.StatusServiceUnavailable)
	case data.SiteID != id:
		fail(http.StatusNotFound)
	default:
		writeSPAJSON(w, http.StatusOK, data)
	}
}
