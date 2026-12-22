package panelhttp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/provision"
	"github.com/nakroteck/nakpanel/internal/control/serveradmin"
	"github.com/nakroteck/nakpanel/internal/types"
)

// Server-level backup management routes (admin-only). Mutations that change
// destinations or expose the archive key require recent re-authentication.

type serverBackupService interface {
	ListBackupDestinations(context.Context) ([]serveradmin.BackupDestination, error)
	SaveBackupDestination(context.Context, serveradmin.SaveBackupDestinationParams) (serveradmin.BackupDestination, error)
	DeleteBackupDestination(context.Context, string, int64, string) error
	TestBackupDestinationByName(context.Context, string) (types.TestBackupDestinationResult, error)
	InitBackupKey(context.Context, int64, string, bool) (string, string, error)
	BackupKeyFingerprint(context.Context) (string, bool, error)
	QueueServerBackup(context.Context, string, int64, string, bool) (int64, error)
	ListServerBackups(context.Context, int) ([]serveradmin.ServerBackup, error)
}

func (s *Server) registerServerBackupRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /tools-settings/backups/rotation", s.handleWebsiteRotation)
	mux.HandleFunc("GET /tools-settings/backups/status", s.handleServerBackupStatus)
	mux.HandleFunc("POST /tools-settings/backups/incremental", s.handleIncrementalBackup)
	mux.HandleFunc("POST /tools-settings/backups/destinations", s.handleServerBackupSaveDestination)
	mux.HandleFunc("POST /tools-settings/backups/destinations/delete", s.handleServerBackupDeleteDestination)
	mux.HandleFunc("POST /tools-settings/backups/destinations/test", s.handleServerBackupTestDestination)
	mux.HandleFunc("POST /tools-settings/backups/run", s.handleServerBackupRun)
	mux.HandleFunc("POST /tools-settings/backups/key/init", s.handleServerBackupKeyInit)
}

func (s *Server) serverBackups(w http.ResponseWriter) (serverBackupService, bool) {
	service, ok := s.serverAdmin.(serverBackupService)
	if !ok {
		writeSPAError(w, http.StatusServiceUnavailable, "Server backups are unavailable")
		return nil, false
	}
	return service, true
}

func (s *Server) handleServerBackupStatus(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	service, ok := s.serverBackups(w)
	if !ok {
		return
	}
	destinations, err := service.ListBackupDestinations(r.Context())
	if err != nil {
		writeSPAError(w, http.StatusBadGateway, "Backup destinations could not be listed")
		return
	}
	backups, err := service.ListServerBackups(r.Context(), 25)
	if err != nil {
		writeSPAError(w, http.StatusBadGateway, "Server backups could not be listed")
		return
	}
	fingerprint, keyPresent, err := service.BackupKeyFingerprint(r.Context())
	if err != nil {
		writeSPAError(w, http.StatusServiceUnavailable, "Cannot read the archive key. Check the server secret store and keyring.")
		return
	}
	var schedules []provision.IncrementalSchedule
	if inc, ready := s.phase6.(incrementalBackupManager); ready && !r.URL.Query().Has("support_customer_id") {
		schedules, err = inc.IncrementalSchedules(r.Context(), actor)
		if err != nil {
			schedules = nil
		}
	}
	state, guidance := serveradmin.RecoveryStatus(destinations, keyPresent, time.Now())
	w.Header().Set("Cache-Control", "no-store")
	writeSPAJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"key_present": keyPresent, "recovery_status": state, "recovery_guidance": guidance,
		"key_fingerprint": fingerprint,
		"destinations":    destinations,
		"backups":         backups,
		"smtp_configured": s.smtpConfigured, "incremental": schedules,
	})
}

type serverBackupDestinationInput struct {
	CreateOnly      bool            `json:"create_only"`
	Name            string          `json:"name"`
	Kind            string          `json:"kind"`
	Enabled         *bool           `json:"enabled,omitempty"`
	Settings        json.RawMessage `json:"settings,omitempty"`
	Credential      json.RawMessage `json:"credential,omitempty"`
	ScheduleCron    string          `json:"schedule_cron,omitempty"`
	RetentionCount  int             `json:"retention_count,omitempty"`
	RetentionDays   *int            `json:"retention_days,omitempty"`
	IncludeMailData *bool           `json:"include_mail_data,omitempty"`
	NotifyEmail     string          `json:"notify_email,omitempty"`
}

func decodeBackupJSON(r *http.Request, dst any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	return decoder.Decode(dst)
}

func (s *Server) handleServerBackupSaveDestination(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	service, ok := s.serverBackups(w)
	if !ok {
		return
	}
	if !s.sessions.RecentlyAuthenticated(user, 10*time.Minute) {
		writeSPAError(w, http.StatusPreconditionRequired, "Recent authentication is required")
		return
	}
	var input serverBackupDestinationInput
	if err := decodeBackupJSON(r, &input); err != nil {
		writeSPAError(w, http.StatusBadRequest, "Invalid backup destination payload")
		return
	}
	params := serveradmin.SaveBackupDestinationParams{
		CreateOnly:      input.CreateOnly,
		Name:            input.Name,
		Kind:            input.Kind,
		Enabled:         true,
		Settings:        input.Settings,
		ScheduleCron:    input.ScheduleCron,
		RetentionCount:  input.RetentionCount,
		RetentionDays:   30,
		IncludeMailData: true,
		NotifyEmail:     input.NotifyEmail,
		ActorUserID:     user.ID,
	}
	if input.Enabled != nil {
		params.Enabled = *input.Enabled
	}
	if input.RetentionDays != nil {
		params.RetentionDays = *input.RetentionDays
	}
	if input.IncludeMailData != nil {
		params.IncludeMailData = *input.IncludeMailData
	}
	if params.RetentionCount == 0 {
		params.RetentionCount = 7
	}
	if len(input.Credential) > 0 && string(input.Credential) != "null" {
		params.Credential = []byte(input.Credential)
	}
	item, err := service.SaveBackupDestination(r.Context(), params)
	if err != nil {
		writeSPAError(w, http.StatusBadRequest, err.Error())
		return
	}
	s.recordAudit(r.Context(), user, 0, 0, "server.backup_destination_saved_ui", "server_backup_destination", item.ID, map[string]any{"name": item.Name})
	writeSPAJSON(w, http.StatusOK, map[string]any{"ok": true, "destination": item})
}

type serverBackupNameInput struct {
	Name string `json:"name"`
}

func (s *Server) handleServerBackupDeleteDestination(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	service, ok := s.serverBackups(w)
	if !ok {
		return
	}
	if !s.sessions.RecentlyAuthenticated(user, 10*time.Minute) {
		writeSPAError(w, http.StatusPreconditionRequired, "Recent authentication is required")
		return
	}
	var input serverBackupNameInput
	if err := decodeBackupJSON(r, &input); err != nil || strings.TrimSpace(input.Name) == "" {
		writeSPAError(w, http.StatusBadRequest, "A destination name is required")
		return
	}
	if err := service.DeleteBackupDestination(r.Context(), input.Name, user.ID, ""); err != nil {
		writeSPAError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeSPAJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleServerBackupTestDestination(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	service, ok := s.serverBackups(w)
	if !ok {
		return
	}
	var input serverBackupNameInput
	if err := decodeBackupJSON(r, &input); err != nil || strings.TrimSpace(input.Name) == "" {
		writeSPAError(w, http.StatusBadRequest, "A destination name is required")
		return
	}
	result, err := service.TestBackupDestinationByName(r.Context(), input.Name)
	if err != nil {
		writeSPAError(w, http.StatusBadGateway, err.Error())
		return
	}
	if !result.OK {
		writeSPAError(w, http.StatusBadGateway, "Destination probe failed. Check the endpoint, credentials and read, write and delete permissions.")
		return
	}
	writeSPAJSON(w, http.StatusOK, map[string]any{"ok": true, "result": result})
}

type serverBackupRunInput struct {
	Destination string `json:"destination"`
}

func (s *Server) handleServerBackupRun(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	service, ok := s.serverBackups(w)
	if !ok {
		return
	}
	var input serverBackupRunInput
	if err := decodeBackupJSON(r, &input); err != nil || strings.TrimSpace(input.Destination) == "" {
		writeSPAError(w, http.StatusBadRequest, "A destination name is required")
		return
	}
	backupID, err := service.QueueServerBackup(r.Context(), input.Destination, user.ID, "", false)
	if err != nil {
		writeSPAError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeSPAJSON(w, http.StatusOK, map[string]any{"ok": true, "backup_id": backupID})
}

type serverBackupKeyInput struct {
	Force bool `json:"force,omitempty"`
}

func (s *Server) handleServerBackupKeyInit(w http.ResponseWriter, r *http.Request) {
	user, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	service, ok := s.serverBackups(w)
	if !ok {
		return
	}
	if !s.sessions.RecentlyAuthenticated(user, 10*time.Minute) {
		writeSPAError(w, http.StatusPreconditionRequired, "Recent authentication is required")
		return
	}
	var input serverBackupKeyInput
	if err := decodeBackupJSON(r, &input); err != nil && err != io.EOF {
		writeSPAError(w, http.StatusBadRequest, "Invalid payload")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	encoded, fingerprint, err := service.InitBackupKey(r.Context(), user.ID, "", input.Force)
	if err != nil {
		writeSPAError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeSPAJSON(w, http.StatusOK, map[string]any{
		"ok":  true,
		"key": encoded, "fingerprint": fingerprint,
		"notice": "Store this key offline now; it is shown exactly once and archives cannot be restored without it.",
	})
}

type incrementalBackupManager interface {
	IncrementalSchedules(context.Context, auth.SessionUser) ([]provision.IncrementalSchedule, error)
	ChangeIncremental(context.Context, auth.SessionUser, provision.IncrementalChange) error
}

func (s *Server) handleIncrementalBackup(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	manager, ok := s.phase6.(incrementalBackupManager)
	if !ok || r.URL.RawQuery != "" {
		writeSPAError(w, 404, "Incremental backups are unavailable.")
		return
	}
	if !s.sessions.RecentlyAuthenticated(actor, 10*time.Minute) {
		writeSPAError(w, 428, "Administrator authentication required.")
		return
	}
	var input provision.IncrementalChange
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
		writeSPAError(w, 400, "Check the selected schedule.")
		return
	}
	if err := manager.ChangeIncremental(r.Context(), actor, input); err != nil {
		writeSPAError(w, 409, "Refresh the schedule. Check site status, plan permissions and repository limits before retrying.")
		return
	}
	writeSPAJSON(w, 200, map[string]bool{"ok": true})
}

type websiteRotationManager interface {
	WebsiteRotation(context.Context) (serveradmin.WebsiteRotation, error)
	SetWebsiteRotation(context.Context, int64, bool, int64) error
}

func (s *Server) handleWebsiteRotation(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if r.URL.Query().Has("support_customer_id") {
		http.Error(w, "Leave support view first", 403)
		return
	}
	redirect := func(notice string) {
		http.Redirect(w, r, "/tools-settings/backups?notice="+notice+"#rotation", http.StatusSeeOther)
	}
	if !s.sessions.RecentlyAuthenticated(actor, 10*time.Minute) {
		redirect("rotation-auth")
		return
	}
	service, ok := s.serverAdmin.(websiteRotationManager)
	if !ok {
		http.Error(w, "Backup settings unavailable", 503)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "Invalid form", 400)
		return
	}
	mode := r.PostForm.Get("mode")
	revision, err := strconv.ParseInt(r.PostForm.Get("revision"), 10, 64)
	if err != nil || revision < 0 || (mode != "enable" && mode != "disable") || (mode == "enable" && r.PostForm.Get("confirm") != "yes") {
		http.Error(w, "Review the rotation policy before enabling removal", 400)
		return
	}
	if err = service.SetWebsiteRotation(r.Context(), actor.ID, mode == "enable", revision); err != nil {
		if errors.Is(err, serveradmin.ErrRotationChanged) {
			redirect("rotation-changed")
			return
		}
		http.Error(w, "Could not save website backup rotation", 503)
		return
	}
	redirect("rotation-saved")
}
