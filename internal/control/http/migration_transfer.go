package panelhttp

import (
	"context"
	"crypto/subtle"
	"errors"
	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/filemanager"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
)

type migrationStager interface {
	StageMigration(context.Context, auth.SessionUser, int64, string, string, io.Reader) error
}

func migrationTransferUpload(r *http.Request) bool {
	if r.Method != http.MethodPost || r.URL.Path != "/tools-settings/migration/transfer" {
		return false
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && media == "multipart/form-data"
}

func (s *Server) stageMigration(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	const target = "/tools-settings/migration"
	fail := func(msg string) { redirectFormError(w, r, target, msg) }
	if !migrationTransferUpload(r) || r.ParseMultipartForm(256<<10) != nil || r.MultipartForm == nil {
		http.Error(w, "Invalid migration upload", http.StatusBadRequest)
		return
	}
	defer r.MultipartForm.RemoveAll()
	expected := csrfToken(r)
	if expected == "" || len(r.PostForm["csrf_token"]) != 1 || subtle.ConstantTimeCompare([]byte(expected), []byte(r.PostForm.Get("csrf_token"))) != 1 {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	service, ok := s.files.(migrationStager)
	if !ok {
		fail("Website file transfers are unavailable.")
		return
	}
	siteID, err := strconv.ParseInt(r.PostForm.Get("site_id"), 10, 64)
	if err != nil || siteID <= 0 || len(r.PostForm["site_id"]) != 1 || len(r.PostForm["domain"]) != 1 || len(r.PostForm["sha256"]) != 1 || len(r.MultipartForm.File) != 1 || len(r.MultipartForm.File["archive"]) != 1 {
		fail("Select one website, confirm the domain and supply one ZIP with its SHA-256 checksum.")
		return
	}
	header := r.MultipartForm.File["archive"][0]
	if header.Size < 1 || header.Size > 32<<20 || header.Size > s.files.UploadMaxBytes() {
		fail("Choose a ZIP up to 32 MiB within the server’s file upload limit.")
		return
	}
	f, err := header.Open()
	if err != nil {
		fail("The ZIP could not be opened.")
		return
	}
	defer f.Close()
	field := func(name string) string { return strings.ToLower(strings.TrimSpace(r.PostForm.Get(name))) }
	err = service.StageMigration(r.Context(), actor, siteID, field("domain"), field("sha256"), f)
	switch {
	case errors.Is(err, filemanager.ErrForbidden), errors.Is(err, filemanager.ErrNotFound):
		fail("Confirm the exact active domain and check the subscription’s hosting and staging permissions.")
	case errors.Is(err, filemanager.ErrConflict):
		fail("A staging directory already exists for this archive. Review it before retrying.")
	case errors.Is(err, filemanager.ErrMigrationChecksum):
		fail("The SHA-256 checksum does not match this file. Verify the source archive before continuing.")
	case err != nil:
		fail("Transfer could not be confirmed. Review the website’s migration directory, ZIP limits and disk quota before retrying.")
	default:
		http.Redirect(w, r, target+"?notice=migration-staged", http.StatusSeeOther)
	}
}
