package panelhttp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/provision"
	"github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/control/sitehook"
	"github.com/nakroteck/nakpanel/internal/control/web"
	"github.com/nakroteck/nakpanel/internal/control/workspace"
)

type siteStatusReader interface {
	ReadSiteStatus(context.Context, auth.SessionUser, int64) (workspace.SiteStatus, error)
}

type siteResourceReader interface {
	ReadSiteResource(context.Context, auth.SessionUser, int64, string) (workspace.SiteResource, error)
}

func (s *Server) registerSiteAPI(mux *http.ServeMux) {
	mux.HandleFunc("GET /sites/{id}/api", s.handleSiteTool("api"))
	mux.HandleFunc("POST /sites/{id}/api/webhook", s.siteEndpoint("webhook-form"))
	const base = "/api/workspace/sites/{id}/"
	for _, name := range []string{"status", "limits", "mail", "cron", "backups", "webhook"} {
		mux.HandleFunc("GET "+base+name, s.siteEndpoint(name))
	}
	for _, name := range []string{"backups", "webhook"} {
		mux.HandleFunc("POST "+base+name, s.siteEndpoint(name))
	}
}

func (s *Server) siteEndpoint(resource string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		fail := func(status int) {
			if resource == "webhook-form" {
				http.Error(w, http.StatusText(status), status)
				return
			}
			writeSPAJSON(w, status, map[string]any{"status": status, "error": http.StatusText(status)})
		}
		if len(r.Header.Values("Authorization")) != 0 {
			fail(401)
			return
		}
		actor, ok := s.currentUser(w, r, func() { fail(401) })
		if !ok {
			return
		}
		id, err := parsePositivePathID(r, "id")
		if err != nil || strconv.FormatInt(id, 10) != r.PathValue("id") || !actor.Role.Valid() || actor.ID <= 0 {
			fail(404)
			return
		}
		if r.URL.RawQuery != "" {
			fail(400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		var data any
		code := http.StatusOK
		switch resource {
		case "webhook", "webhook-form":
			if actor.Role != auth.RoleAdmin {
				fail(404)
				return
			}
			if r.Method == http.MethodPost {
				var p sitehook.Preferences
				p, err = readWebhookPreferences(w, r, resource == "webhook-form")
				if err == nil {
					err = s.siteHook.Save(ctx, actor, id, p)
				}
				if resource == "webhook-form" && (err == nil || errors.Is(err, sitehook.ErrConflict)) {
					notice := "webhook-saved"
					if err != nil {
						notice = "webhook-conflict"
					}
					http.Redirect(w, r, "/sites/"+strconv.FormatInt(id, 10)+"/api?notice="+notice, http.StatusSeeOther)
					return
				}
				data = map[string]bool{"saved": true}
			} else {
				data, err = s.siteHook.Settings(ctx, actor, id)
			}
		case "status":
			reader, ok := s.workspace.(siteStatusReader)
			if !ok {
				fail(503)
				return
			}
			status, e := reader.ReadSiteStatus(ctx, actor, id)
			if e == nil && status.SiteID != id {
				fail(404)
				return
			}
			data, err = status, e
		default:
			if resource == "backups" && r.Method == http.MethodPost {
				var input struct {
					Domain string `json:"confirm_domain"`
				}
				if !decodeSiteRequest(w, r, &input) || input.Domain == "" {
					fail(400)
					return
				}
				data, err = s.queueSiteBackup(ctx, actor, id, input.Domain)
				code = http.StatusAccepted
			} else {
				reader, ok := s.workspace.(siteResourceReader)
				if !ok {
					fail(503)
					return
				}
				result, e := reader.ReadSiteResource(ctx, actor, id, resource)
				if e == nil && result.SiteID != id {
					fail(404)
					return
				}
				data, err = result, e
			}
		}
		switch {
		case errors.Is(err, workspace.ErrNotFound), errors.Is(err, provision.ErrForbidden):
			fail(404)
		case errors.Is(err, sitehook.ErrInvalid):
			fail(400)
		case errors.Is(err, sitehook.ErrConflict), errors.Is(err, errSiteConflict), errors.Is(err, quota.ErrExceeded), errors.Is(err, quota.ErrNoActiveSubscription):
			fail(409)
		case err != nil:
			fail(503)
		default:
			writeSPAJSON(w, code, data)
		}
	}
}

func decodeSiteRequest(w http.ResponseWriter, r *http.Request, dst any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	return dec.Decode(dst) == nil && dec.Decode(new(any)) == io.EOF
}

var errSiteConflict = errors.New("site changed or inactive")

func (s *Server) queueSiteBackup(ctx context.Context, actor auth.SessionUser, id int64, domain string) (any, error) {
	reader, ok := s.workspace.(siteStatusReader)
	if !ok || s.phase6 == nil {
		return nil, errors.New("backup manager unavailable")
	}
	status, err := reader.ReadSiteStatus(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	req, customer, allowed := status.BackupRequest()
	if !allowed || status.SiteID != id || req.SubscriptionID <= 0 {
		return nil, workspace.ErrNotFound
	}
	if status.Domain != domain || status.State != "active" || status.Desired != "active" {
		return nil, errSiteConflict
	}
	backup, err := s.phase6.CreateBackupFor(ctx, actor, actor.ID, req)
	if err != nil {
		return nil, err
	}
	s.recordAudit(ctx, actor, customer, req.SubscriptionID, "backup.queued", "backup", backup, map[string]any{"site_id": id, "source": "site_api"})
	return map[string]int64{"site_id": id, "backup_id": backup}, nil
}

func readWebhookPreferences(w http.ResponseWriter, r *http.Request, form bool) (sitehook.Preferences, error) {
	if form {
		if r.ParseForm() != nil {
			return sitehook.Preferences{}, sitehook.ErrInvalid
		}
		revision, err := strconv.ParseInt(r.PostForm.Get("revision"), 10, 64)
		if err != nil || r.PostForm.Get("action") != "save" {
			return sitehook.Preferences{}, sitehook.ErrInvalid
		}
		return sitehook.Preferences{Enabled: r.PostForm.Get("enabled") == "true", Revision: revision, Binding: r.PostForm.Get("binding"), Topics: append([]string{}, r.PostForm["topics"]...)}, nil
	}
	var body struct {
		Enabled  *bool    `json:"enabled"`
		Revision *int64   `json:"revision"`
		Binding  string   `json:"binding"`
		Topics   []string `json:"topics"`
	}
	if !decodeSiteRequest(w, r, &body) || body.Enabled == nil || body.Revision == nil || body.Binding == "" || body.Topics == nil {
		return sitehook.Preferences{}, sitehook.ErrInvalid
	}
	return sitehook.Preferences{Enabled: *body.Enabled, Revision: *body.Revision, Binding: body.Binding, Topics: body.Topics}, nil
}

func (s *Server) loadSiteAPI(ctx context.Context, actor auth.SessionUser, view *web.WorkspaceView) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	reader, ok := s.workspace.(siteStatusReader)
	if !ok {
		return
	}
	status, err := reader.ReadSiteStatus(ctx, actor, view.DetailID)
	if err != nil || status.SiteID != view.DetailID {
		return
	}
	_, _, backup := status.BackupRequest()
	view.SiteAPI = map[string]bool{"mail": status.Mail != nil, "cron": status.Tasks != nil, "backups": backup}
	if actor.Role != auth.RoleAdmin || view.SupportCustomerID != 0 {
		return
	}
	settings, err := s.siteHook.Settings(ctx, actor, view.DetailID)
	if err == nil {
		view.SiteWebhook = &settings
	} else if !errors.Is(err, workspace.ErrNotFound) {
		view.SiteWebhookError = true
	}
}
