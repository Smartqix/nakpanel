package ops

import (
	"context"
	"errors"
	"time"

	"github.com/nakroteck/nakpanel/internal/hostpg"
	"github.com/nakroteck/nakpanel/internal/types"
)

type HostingPostgreSQL struct{}

func (HostingPostgreSQL) CreateDatabase(ctx context.Context, req types.CreateDatabaseReq) error {
	if req.Engine != types.EnginePgSQL || req.DatabaseID <= 0 {
		return ErrEngineNotImplemented
	}
	if err := ValidateCreateDatabaseRequest(req); err != nil {
		return err
	}
	return hostpg.Ensure(ctx, hostpg.Target{DatabaseID: req.DatabaseID, Name: req.DBName, Principal: req.DBUser}, req.Password)
}
func pgTarget(t types.DatabaseAdminTarget) hostpg.Target {
	return hostpg.Target{DatabaseID: t.DatabaseID, Name: t.Name, Principal: t.Principal}
}
func inspectHostingPostgres(ctx context.Context, t types.DatabaseAdminTarget, storage bool) (types.DatabaseAdminSnapshot, error) {
	state := types.TrackedDatabaseState{DatabaseID: t.DatabaseID, Name: t.Name, Principal: t.Principal, OwnershipVerified: true, DatabaseExists: true, PrincipalExists: true}
	if storage {
		result, err := hostpg.Inspect(ctx, pgTarget(t))
		if err != nil {
			return types.DatabaseAdminSnapshot{}, err
		}
		state.Storage = &types.DatabaseStorage{Tables: result.Tables, DataBytes: result.Data, IndexBytes: result.Indexes}
		for _, item := range result.Largest {
			state.Storage.Largest = append(state.Storage.Largest, types.DatabaseTableStorage{Table: item.Name, Bytes: item.Bytes})
		}
	} else if err := hostpg.Verify(ctx, pgTarget(t)); err != nil {
		return types.DatabaseAdminSnapshot{}, err
	}
	return types.DatabaseAdminSnapshot{CheckedAt: time.Now().UTC(), Server: types.DatabaseServerHealth{Engine: "pgsql", Available: true}, Databases: []types.TrackedDatabaseState{state}}, nil
}
func manageHostingPostgres(ctx context.Context, req types.ManageDatabaseAdminReq) (types.ManageDatabaseAdminResult, error) {
	var result types.ManageDatabaseAdminResult
	t := pgTarget(req.Target)
	if req.Action != types.DatabaseAdminRotatePassword {
		return result, errors.New("unsupported hosted PostgreSQL operation")
	}
	if err := hostpg.Verify(ctx, t); err != nil {
		return result, err
	}
	if err := hostpg.Ensure(ctx, t, req.Password); err != nil {
		return result, err
	}
	return types.ManageDatabaseAdminResult{DatabaseID: t.DatabaseID, Action: req.Action, Changed: true, CheckedAt: time.Now().UTC()}, nil
}

// Website archives are keyed by database name. Validate every PostgreSQL
// binding before dispatch so a dump can never run through another engine.
func pgBindings(names []string, targets []hostpg.Target) (map[string]hostpg.Target, error) {
	result := make(map[string]hostpg.Target, len(targets))
	available := map[string]bool{}
	for _, name := range names {
		available[name] = true
	}
	for _, target := range targets {
		if target.Validate() != nil || !available[target.Name] || result[target.Name].DatabaseID != 0 {
			return nil, errors.New("invalid PostgreSQL backup scope")
		}
		result[target.Name] = target
	}
	return result, nil
}
