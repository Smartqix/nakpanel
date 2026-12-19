package ops

import (
	"context"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestDatabaseStorageRequiresOwnedUnsharedSchema(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	state := types.TrackedDatabaseState{Name: "owned_01", DatabaseExists: true, PrincipalExists: true}
	if got, err := inspectDatabaseStorage(ctx, db, state); err != nil || got != nil {
		t.Fatal("unverified schema inspected")
	}
	state.OwnershipVerified = true
	state.PrincipalShared = true
	if got, err := inspectDatabaseStorage(ctx, db, state); err != nil || got != nil {
		t.Fatal("shared principal inspected")
	}
	state.PrincipalShared = false
	columns := []string{"TABLE_NAME", "allocated", "n", "d", "i"}
	for _, count := range []int{0, 12} {
		rows := sqlmock.NewRows(columns)
		if count > 0 {
			rows.AddRow("wp_posts", 73, count, 190, 20)
		}
		mock.ExpectQuery(regexp.QuoteMeta(databaseStorageQuery)).WithArgs(state.Name, state.Name).WillReturnRows(rows)
		got, err := inspectDatabaseStorage(ctx, db, state)
		if err != nil || got == nil || got.Tables != count || (count > 0 && (got.IndexBytes != 20 || got.Largest[0].Bytes != 73)) {
			t.Fatalf("got %#v %v", got, err)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
