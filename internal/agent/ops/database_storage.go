package ops

import (
	"context"

	"github.com/nakroteck/nakpanel/internal/types"
)

// Only inspect base tables. The window totals cover the whole schema, while
// MariaDB bounds the amount of tenant-controlled metadata sent to the panel.
const databaseStorageQuery = `SELECT TABLE_NAME, COALESCE(DATA_LENGTH,0)+COALESCE(INDEX_LENGTH,0) AS allocated,
 COUNT(*) OVER (), SUM(COALESCE(DATA_LENGTH,0)) OVER (), SUM(COALESCE(INDEX_LENGTH,0)) OVER ()
 FROM information_schema.TABLES
 WHERE TABLE_SCHEMA=? AND BINARY TABLE_SCHEMA=BINARY ? AND TABLE_TYPE='BASE TABLE'
 ORDER BY allocated DESC, TABLE_NAME LIMIT 8`

func inspectDatabaseStorage(ctx context.Context, db databaseAdminDB, state types.TrackedDatabaseState) (*types.DatabaseStorage, error) {
	if !state.OwnershipVerified || !state.DatabaseExists || !state.PrincipalExists || state.PrincipalShared || state.LastError != "" {
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, databaseStorageQuery, state.Name, state.Name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := &types.DatabaseStorage{Largest: []types.DatabaseTableStorage{}}
	for rows.Next() {
		var item types.DatabaseTableStorage
		if err := rows.Scan(&item.Table, &item.Bytes, &result.Tables, &result.DataBytes, &result.IndexBytes); err != nil {
			return nil, err
		}
		result.Largest = append(result.Largest, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return result, nil
}
