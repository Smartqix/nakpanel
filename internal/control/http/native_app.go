package panelhttp

import (
	"context"
	"net/http"
	"strconv"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/types"
)

type NativeAppService interface {
	Run(context.Context, auth.SessionUser, int64, types.NativeCommand) (types.NativeStatus, error)
}

func (s *Server) handleNativeApp(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	id, err := parsePositivePathID(r, "id")
	if err != nil || actor.Role != auth.RoleAdmin || s.nativeApps == nil || r.ParseForm() != nil || r.Form.Has("support_customer_id") {
		http.NotFound(w, r)
		return
	}
	for key, values := range r.PostForm {
		switch key {
		case "action", "revision", "source", "runtime", "csrf_token":
			if len(values) == 1 {
				continue
			}
		}
		http.Error(w, "Unexpected application field.", http.StatusBadRequest)
		return
	}
	rev, err := strconv.ParseInt(r.PostForm.Get("revision"), 10, 64)
	command := types.NativeCommand{Action: r.PostForm.Get("action"), Runtime: r.PostForm.Get("runtime"), Revision: rev, Source: r.PostForm.Get("source")}
	if err != nil || command.Action == "status" || command.Validate() != nil {
		http.Error(w, "Choose an application action and supply one source file of up to 64 KiB for deployment.", http.StatusBadRequest)
		return
	}
	result, err := s.nativeApps.Run(r.Context(), actor, id, command)
	s.recordAudit(context.WithoutCancel(r.Context()), actor, 0, 0, "native.application."+command.Action, "site", id, map[string]any{"success": err == nil, "release_id": result.ReleaseID, "runtime": result.Runtime})
	if err != nil {
		http.Error(w, "Application change failed. Refresh Applications, check site permissions and verify the release health response.", http.StatusConflict)
		return
	}
	s.writePHPApplicationSuccess(w, r, actor, id, http.StatusOK, "native-app-updated", map[string]any{"ok": true, "application": result})
}
