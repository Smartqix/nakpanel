package panelhttp

import (
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/nativeapp"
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
	if err != nil || actor.Role != auth.RoleAdmin || s.nativeApps == nil || parseFileFormValues(r) != nil || r.Form.Has("support_customer_id") {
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
	if r.MultipartForm != nil && len(r.MultipartForm.File) > 0 {
		var valid bool
		command.Archive, valid = readNativeZIP(r.MultipartForm.File["archive"])
		extras, hasExtras := r.MultipartForm.File["dependencies"]
		if !valid || r.PostForm.Has("source") || len(r.MultipartForm.File) > 2 || len(r.MultipartForm.File) == 2 && !hasExtras {
			http.Error(w, "Choose one application ZIP and at most one dependency ZIP.", 400)
			return
		}
		if hasExtras {
			deps, ok := readNativeZIP(extras)
			if !ok {
				http.Error(w, "Choose one dependency ZIP up to 512 KiB.", 400)
				return
			}
			combined, mergeErr := nativeapp.PreparePackage(nativeapp.Runtime(command.Runtime), command.Archive, deps)
			if mergeErr != nil {
				http.Error(w, "Check the combined ZIP limits and use node_modules/ for Node.js or vendor/ for Python. Remove duplicate files and links.", 400)
				return
			}
			command.Archive = combined
		}
		files, e := nativeapp.Unpack(nativeapp.Runtime(command.Runtime), command.Archive)
		if e != nil {
			http.Error(w, "Check the ZIP contents and limits. Include app.mjs or app.py at the root, with no hidden paths, links or unsupported file types.", 400)
			return
		}
		if command.Action == "review" && err == nil && rev >= 0 {
			w.Header().Set("Cache-Control", "private, no-store")
			writeSPAJSON(w, http.StatusOK, map[string]any{"review": nativeapp.DependencyReview(nativeapp.Runtime(command.Runtime), files)})
			return
		}
	}
	if err != nil || command.Action == "status" || command.Validate() != nil {
		http.Error(w, "Choose an application action and supply one source file of up to 64 KiB or one ZIP of up to 512 KiB for deployment.", http.StatusBadRequest)
		return
	}
	result, err := s.nativeApps.Run(r.Context(), actor, id, command)
	s.recordAudit(context.WithoutCancel(r.Context()), actor, 0, 0, "native.application."+command.Action, "site", id, map[string]any{"success": err == nil, "release_id": result.ReleaseID, "runtime": result.Runtime, "zip": len(command.Archive) > 0})
	if err != nil {
		http.Error(w, "Application change failed. Refresh Applications, check site permissions and verify the release health response.", http.StatusConflict)
		return
	}
	s.writePHPApplicationSuccess(w, r, actor, id, http.StatusOK, "native-app-updated", map[string]any{"ok": true, "application": result})
}

func readNativeZIP(files []*multipart.FileHeader) ([]byte, bool) {
	if len(files) != 1 || files[0].Size <= 0 || files[0].Size > types.MaxNativeArchive || !strings.HasSuffix(strings.ToLower(files[0].Filename), ".zip") {
		return nil, false
	}
	f, err := files[0].Open()
	if err != nil {
		return nil, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, types.MaxNativeArchive+1))
	return data, err == nil && int64(len(data)) == files[0].Size
}
