package databaseadmin

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/nakroteck/nakpanel/internal/types"
)

type databaseStorageAgent struct {
	fakeAgent
	bad bool
}

func (a *databaseStorageAgent) InspectDatabaseAdmin(_ context.Context, req types.InspectDatabaseAdminReq) (types.DatabaseAdminSnapshot, error) {
	if !req.IncludeStorage || len(req.Targets) != 1 || req.Targets[0].DatabaseID != 9 {
		return types.DatabaseAdminSnapshot{}, nil
	}
	id := int64(9)
	if a.bad {
		id++
	}
	return types.DatabaseAdminSnapshot{Databases: []types.TrackedDatabaseState{{DatabaseID: id, Name: "np_app", Principal: "np_user", OwnershipVerified: true, PrincipalExists: true, DatabaseExists: true, Storage: &types.DatabaseStorage{Tables: 6}}}}, nil
}

func TestDatabaseStorageScopedToActiveTenantAndAgentTarget(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := new(databaseStorageAgent)
	m := NewManager(db, a, nil, nil)
	for _, bad := range []bool{false, true} {
		a.bad = bad
		mock.ExpectQuery("SELECT d.id,d.db_name,d.db_user,d.engine FROM databases d").WithArgs(9, 8, 7).WillReturnRows(sqlmock.NewRows([]string{"id", "name", "principal", "engine"}).AddRow(9, "np_app", "np_user", "mariadb"))
		out, err := m.StorageForSubscription(context.Background(), 9, 8, 7)
		if bad != (err != nil) || (!bad && out.Tables != 6) {
			t.Fatalf("got %#v %v", out, err)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
