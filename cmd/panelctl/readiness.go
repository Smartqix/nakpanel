package main

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/readiness"
)

func runReadiness(ctx context.Context, dsn, actor string, args []string, in io.Reader) error {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return err
	}
	defer db.Close()
	if len(args) == 1 && args[0] == "advisories" {
		return readiness.Import(ctx, db, in)
	}
	if len(args) != 5 || args[0] != "record" || args[2] != "pass" && args[2] != "fail" {
		return errors.New("usage: readiness record CHECK pass|fail RFC3339 EVIDENCE-ID | readiness advisories < file")
	}
	at, err := time.Parse(time.RFC3339, args[3])
	if err != nil {
		return err
	}
	return readiness.Record(ctx, db, args[1], actor, args[4], args[2] == "pass", at)
}
