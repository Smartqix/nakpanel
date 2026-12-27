package quota

import (
	"context"
	"slices"
	"testing"

	"github.com/nakroteck/nakpanel/internal/types"
)

func TestRetiredAddonsStayAttachedButCannotBeAddedPostgreSQL(t *testing.T) {
	db := planPHPPostgres(t)
	planPHPCommand(t, db)
	store, ctx := NewSQLStore(db), context.Background()
	add := func(name string) int64 {
		t.Helper()
		addon, err := store.UpsertAddonPlan(ctx, types.AddonPlan{Name: name, IsActive: true, Entitlements: types.SubscriptionEntitlements{PlanName: name, DiskMB: 16, PHPAllowlist: "8.4"}})
		if err != nil {
			t.Fatal(err)
		}
		return addon.ID
	}
	attached := func() []int64 {
		t.Helper()
		items, err := store.ListSubscriptionSummaries(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			if item.ID == 1 {
				return item.AddonIDs
			}
		}
		t.Fatal("subscription missing")
		return nil
	}
	kept, unused := add("Kept"), add("Unused")
	if err := store.SetSubscriptionAddons(ctx, 1, []int64{kept}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE addon_plans SET is_active=false`); err != nil {
		t.Fatal(err)
	}
	if err := store.SetSubscriptionAddons(ctx, 1, []int64{kept}); err != nil {
		t.Fatalf("saving an unchanged form dropped the retired add-on: %v", err)
	}
	if got := attached(); !slices.Equal(got, []int64{kept}) {
		t.Fatalf("attached add-ons = %v, want %d", got, kept)
	}
	if err := store.SetSubscriptionAddons(ctx, 1, []int64{kept, unused}); err == nil {
		t.Fatal("a retired add-on was newly attached")
	}
	if got := attached(); !slices.Equal(got, []int64{kept}) {
		t.Fatalf("a refused change was partly saved: %v", got)
	}
	if err := store.SetSubscriptionAddons(ctx, 1, nil); err != nil || len(attached()) != 0 {
		t.Fatalf("removal failed: %v, %v", err, attached())
	}
}
