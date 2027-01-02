package panelhttp

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/auth"
	"github.com/nakroteck/nakpanel/internal/control/provision"
	"github.com/nakroteck/nakpanel/internal/control/web"
)

type backupFileService interface {
	backupChunkService
	BackupFileSourceFor(context.Context, auth.SessionUser, int64) (provision.BackupFileSource, error)
	RestoreMissingBackupFileFor(context.Context, auth.SessionUser, provision.BackupFileSource, string, string, int64) error
}

const (
	backupScanLimit      = 512 << 20
	backupExpansionLimit = 2 << 30
	backupFileLimit      = 16 << 20
	backupPageSize       = 50
)

var backupScanSlots = make(chan struct{}, 2)
var errInvalidBackup = errors.New("website archive could not be verified")

// Stream the protected archive through the existing authenticated agent reader.
// Bind every chunk to the same version even when the inventory changes mid-read.
type backupStream struct {
	ctx     context.Context
	service backupChunkService
	actor   auth.SessionUser
	source  provision.BackupFileSource
	offset  int64
	pending []byte
}

func (s *backupStream) Read(p []byte) (int, error) {
	if err := s.ctx.Err(); err != nil {
		return 0, err
	}
	if len(s.pending) == 0 {
		if s.offset == s.source.Size {
			return 0, io.EOF
		}
		const limit = 512 << 10
		c, err := s.service.ReadBackupFor(s.ctx, s.actor, s.source.ID, s.offset, limit)
		if err != nil {
			return 0, err
		}
		if c.BackupID != s.source.ID || c.Offset != s.offset || c.Size != s.source.Size || c.SHA256 != s.source.SHA256 || len(c.Data) == 0 || len(c.Data) > limit || int64(len(c.Data)) > c.Size-s.offset {
			return 0, errInvalidBackup
		}
		s.pending = c.Data
	}
	n := copy(p, s.pending)
	s.pending = s.pending[n:]
	s.offset += int64(n)
	return n, nil
}

func inspectWebsiteArchive(stream *backupStream, model *web.BackupFilesView, selected string) ([]byte, error) {
	b := stream.source
	if b.Size <= 0 || b.Size > backupScanLimit || len(b.SHA256) != 64 {
		return nil, errInvalidBackup
	}
	digest := sha256.New()
	raw := bufio.NewReader(io.TeeReader(stream, digest))
	gz, err := gzip.NewReader(raw)
	if err != nil {
		return nil, err
	}
	defer gz.Close()
	gz.Multistream(false)
	expanded := &io.LimitedReader{R: gz, N: backupExpansionLimit + 1}
	tr := tar.NewReader(expanded)
	var data []byte
	seen := map[string]bool{}
	namesSize := 0
	manifest := false
	query := strings.ToLower(model.Query)
	for {
		if err = stream.ctx.Err(); err != nil {
			return nil, err
		}
		hdr, e := tr.Next()
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil {
			return nil, e
		}
		namesSize += len(hdr.Name)
		if len(seen) >= 100000 || namesSize > 16<<20 || hdr.Size < 0 || hdr.Size > backupExpansionLimit {
			return nil, errInvalidBackup
		}
		name := hdr.Name
		if hdr.Typeflag == tar.TypeDir {
			name = strings.TrimSuffix(name, "/")
		} else if hdr.Typeflag != tar.TypeReg && hdr.Typeflag != tar.TypeSymlink {
			return nil, errInvalidBackup
		}
		if seen[name] {
			return nil, errInvalidBackup
		}
		seen[name] = true
		if name == "manifest.json" && hdr.Typeflag == tar.TypeReg {
			if hdr.Size > 1<<20 {
				return nil, errInvalidBackup
			}
			var m struct {
				Domain string `json:"domain"`
			}
			rawManifest, e := io.ReadAll(tr)
			if e != nil || json.Unmarshal(rawManifest, &m) != nil || m.Domain != b.Domain {
				return nil, errInvalidBackup
			}
			manifest = true
			continue
		}
		if strings.HasPrefix(name, "databases/") && hdr.Typeflag == tar.TypeReg && (strings.HasSuffix(name, ".sql") || strings.HasSuffix(name, ".pgdump")) && provision.BackupFilePathValid(name) {
			continue
		}
		rel, ok := strings.CutPrefix(name, "files/")
		if !ok || !provision.BackupFilePathValid(rel) {
			return nil, errInvalidBackup
		}
		if hdr.Typeflag == tar.TypeDir || hdr.Typeflag == tar.TypeSymlink {
			continue
		}
		if rel == selected {
			if hdr.Size > backupFileLimit {
				return nil, errInvalidBackup
			}
			data = make([]byte, int(hdr.Size))
			if _, err = io.ReadFull(tr, data); err != nil {
				return nil, err
			}
		}
		if strings.Contains(strings.ToLower(rel), query) {
			if model.Total >= model.Page*backupPageSize && len(model.Files) < backupPageSize {
				model.Files = append(model.Files, web.BackupFileItem{Path: rel, Size: hdr.Size})
			}
			model.Total++
		}
	}
	// The gzip footer and the complete compressed checksum must both verify
	// before any selected bytes or file names can leave the handler.
	if tail, e := io.Copy(io.Discard, expanded); e != nil || tail != 0 || expanded.N <= 0 || !manifest {
		return nil, errInvalidBackup
	}
	if _, e := raw.ReadByte(); e != io.EOF || hex.EncodeToString(digest.Sum(nil)) != b.SHA256 {
		return nil, errInvalidBackup
	}
	if selected != "" && data == nil {
		return nil, errInvalidBackup
	}
	model.More = (model.Page+1)*backupPageSize < model.Total
	return data, nil
}

func (s *Server) handleBackupFiles(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.currentUser(w, r)
	if !ok {
		return
	}
	id, err := parsePositivePathID(r, "id")
	service, ready := s.phase6.(backupFileService)
	if err != nil || !ready {
		http.NotFound(w, r)
		return
	}
	var support int64
	if r.PathValue("customerID") != "" {
		support, err = parsePositivePathID(r, "customerID")
		if err != nil || actor.Role != auth.RoleAdmin {
			http.NotFound(w, r)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	b, err := service.BackupFileSourceFor(ctx, actor, id)
	if err != nil || b.ID != id || support > 0 && support != b.CustomerID {
		http.NotFound(w, r)
		return
	}
	model := web.BackupFilesView{ID: id, Domain: b.Domain, CreatedAt: b.CreatedAt, Query: strings.TrimSpace(r.URL.Query().Get("q")), Page: parseBoundedQueryInt(r, "page", 0, 0, 1999), DownloadLimit: backupFileLimit}
	model.FromSubscription = r.URL.Query().Get("from") == "subscription"
	if len(model.Query) > 200 {
		http.Error(w, "Search with a shorter path.", 400)
		return
	}
	if b.SiteID > 0 && s.files != nil {
		site, e := s.files.Site(ctx, actor, b.SiteID)
		if e == nil && site.ID == b.SiteID && site.Domain == b.Domain && site.CustomerID == b.CustomerID && site.SubscriptionID == b.SubscriptionID && site.Status == "active" {
			model.RestoreLimit = min(s.files.UploadMaxBytes(), int64(backupFileLimit))
		}
	}
	selected := r.URL.Query().Get("download")
	if r.Method == http.MethodPost {
		if r.ParseForm() != nil || r.PostForm.Get("confirm") != "true" || r.PostForm.Get("version") != b.SHA256 || model.RestoreLimit <= 0 {
			http.Error(w, "Review this recovery point and confirm the file again.", 409)
			return
		}
		selected = r.PostForm.Get("file")
		if selected == "" {
			http.Error(w, "Select a file.", 400)
			return
		}
	}
	if selected != "" && !provision.BackupFilePathValid(selected) {
		http.Error(w, "Invalid file selection.", 400)
		return
	}
	view := web.WorkspaceView{Route: "backup-files", Title: "Browse backup", Tab: "backups", DetailID: b.SubscriptionID, SupportCustomerID: support, CSRFToken: csrfToken(r), BackupFiles: &model}
	model.Version = b.SHA256
	if b.Size > backupScanLimit {
		model.Error = "This archive exceeds the 512 MB browsing limit. Download the full backup to inspect it locally."
		s.renderRemovalWorkspaceStatus(w, r, actor, view, 413)
		return
	}
	select {
	case backupScanSlots <- struct{}{}:
	default:
		http.Error(w, "Another archive is being read. Please try again shortly.", 429)
		return
	}
	data, err := inspectWebsiteArchive(&backupStream{ctx: ctx, service: service, actor: actor, source: b}, &model, selected)
	<-backupScanSlots
	if err != nil {
		model.Files = nil
		model.Error = "Could not verify this archive or selected file within the browsing limits. Refresh and try again, or download the full backup."
		s.renderRemovalWorkspaceStatus(w, r, actor, view, 422)
		return
	}
	if selected == "" {
		s.renderRemovalWorkspaceStatus(w, r, actor, view, 200)
		return
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(selected)}))
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		if r.Method != http.MethodHead {
			_, _ = w.Write(data)
		}
		return
	}
	if int64(len(data)) > model.RestoreLimit {
		http.Error(w, "This file exceeds the upload limit.", 413)
		return
	}
	token, n, err := s.files.StageUpload(ctx, bytes.NewReader(data))
	if err == nil {
		defer s.files.CleanupTransfer(token)
	}
	if err != nil || n != int64(len(data)) {
		http.Error(w, "Could not stage the selected file.", 503)
		return
	}
	if err = service.RestoreMissingBackupFileFor(ctx, actor, b, selected, token, n); err != nil {
		model.Error = "Could not restore the file. Check that the original folder exists, the file is missing and no other restore is running. Existing files are never replaced."
		s.renderRemovalWorkspaceStatus(w, r, actor, view, 409)
		return
	}
	http.Redirect(w, r, fileListURL(fileRequest{siteID: b.SiteID, supportID: support}, path.Dir(selected), "backup-file-restored"), 303)
}
