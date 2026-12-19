package panelhttp

import (
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
	"github.com/nakroteck/nakpanel/internal/control/migration"
	"github.com/nakroteck/nakpanel/internal/control/web"
)

const migrationFormLimit = migration.MaxInput + (128 << 10)

func migrationUpload(r *http.Request) bool {
	if r.Method != http.MethodPost || r.URL.Path != "/tools-settings/migration" {
		return false
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mediaType == "multipart/form-data"
}

// Only authenticated administrators can reach this preview. Keep the entire
// bounded upload in memory. Never store or reflect the original source file.
func migrationPreview(r *http.Request, d dashboard.Data) web.MigrationPreview {
	if migrationUpload(r) {
		if err := r.ParseMultipartForm(migrationFormLimit); err != nil || r.MultipartForm == nil {
			return web.MigrationPreview{Error: "Upload a single metadata export up to 4 MiB."}
		}
		defer r.MultipartForm.RemoveAll()
	} else if err := r.ParseForm(); err != nil {
		return web.MigrationPreview{Error: "Check the inventory form."}
	}
	source := r.PostForm.Get("source")
	input := r.PostForm.Get("inventory")
	if len(r.PostForm["source"]) != 1 || len(r.PostForm["inventory"]) > 1 || (source != "Plesk" && source != "cPanel") {
		return web.MigrationPreview{Error: "Choose one source panel and one inventory."}
	}
	if r.MultipartForm == nil || len(r.MultipartForm.File) == 0 {
		return web.PreviewMigration(source, input, d)
	}
	invalid := web.MigrationPreview{Source: source, Error: "Choose one Plesk XML or cPanel JSON export up to 4 MiB."}
	if len(r.MultipartForm.File) != 1 || len(r.MultipartForm.File["metadata"]) != 1 {
		return invalid
	}
	if strings.TrimSpace(input) != "" {
		return web.MigrationPreview{Source: source, Error: "Choose a metadata file or paste CSV rows. Submit one at a time."}
	}
	header := r.MultipartForm.File["metadata"][0]
	if header.Size < 1 || header.Size > migration.MaxInput {
		return invalid
	}
	file, err := header.Open()
	if err != nil {
		return invalid
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, migration.MaxInput+1))
	if err != nil {
		return invalid
	}
	return web.PreviewMigrationMetadata(source, data, d)
}
