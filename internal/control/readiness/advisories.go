package readiness

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"time"
)

// Import a reviewed snapshot, never retrieve a customer-supplied feed URL.
func Import(ctx context.Context, db *sql.DB, reader io.Reader) error {
	var input struct {
		Published time.Time
		Entries   []struct{ Kind, Slug, Version, Reference, Severity string }
	}
	const max = 4 << 20
	limited := &io.LimitedReader{R: reader, N: max + 1}
	dec := json.NewDecoder(limited)
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(&struct{}{}) != io.EOF || limited.N <= 0 || input.Published.IsZero() || input.Published.After(time.Now()) || len(input.Entries) == 0 || len(input.Entries) > 20000 {
		return errors.New("invalid advisory snapshot")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rs, err := tx.ExecContext(ctx, `INSERT INTO production_feed(id,published) VALUES(true,$1) ON CONFLICT(id) DO UPDATE SET published=excluded.published WHERE production_feed.published<excluded.published`, input.Published)
	if err != nil {
		return err
	}
	if n, _ := rs.RowsAffected(); n != 1 {
		return errors.New("advisory snapshot already loaded or outdated")
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM production_advisories"); err != nil {
		return err
	}
	for _, e := range input.Entries {
		switch e.Severity {
		case "low", "medium", "high", "critical":
		default:
			return errors.New("invalid severity")
		}
		if !identifier.MatchString(e.Slug) || !identifier.MatchString(e.Version) || !identifier.MatchString(e.Reference) || e.Kind != "plugin" && e.Kind != "theme" && !(e.Kind == "core" && e.Slug == "wordpress") {
			return errors.New("invalid advisory entry")
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO production_advisories(kind,slug,version,reference,severity) VALUES ($1,$2,$3,$4,$5)", e.Kind, e.Slug, e.Version, e.Reference, e.Severity); err != nil {
			return err
		}
	}
	return tx.Commit()
}
