package databaseadmin

import (
	"context"
	"errors"

	"github.com/nakroteck/nakpanel/internal/types"
)

// StorageForSubscription resolves a single active tenant database. Never
// return host status, principal metadata or another target from the agent.
func (m *Manager) StorageForSubscription(ctx context.Context, databaseID, subscriptionID, customerID int64) (types.DatabaseStorage, error) {
	unavailable := errors.New("database storage inspection unavailable")
	if m == nil || m.db == nil || m.agent == nil || databaseID <= 0 || subscriptionID <= 0 || customerID <= 0 {
		return types.DatabaseStorage{}, unavailable
	}
	var target types.DatabaseAdminTarget
	err := m.db.QueryRowContext(ctx, `SELECT d.id,d.db_name,d.db_user,d.engine FROM databases d
 JOIN subscriptions s ON s.id=d.subscription_id AND s.customer_id=d.customer_id
 JOIN customers c ON c.id=s.customer_id
 LEFT JOIN reseller_accounts r ON r.id=c.reseller_id
 WHERE d.id=$1 AND d.subscription_id=$2 AND d.customer_id=$3
 AND d.engine IN ('mariadb','mysql','pgsql') AND d.status='active'
 AND s.status='active' AND c.status='active'
 AND (c.reseller_id IS NULL OR (r.status='active' AND EXISTS(SELECT 1 FROM reseller_subscriptions rs WHERE rs.reseller_id=r.id AND rs.status='active')))`, databaseID, subscriptionID, customerID).Scan(&target.DatabaseID, &target.Name, &target.Principal, &target.Engine)
	if err != nil {
		return types.DatabaseStorage{}, unavailable
	}
	result, err := m.agent.InspectDatabaseAdmin(ctx, types.InspectDatabaseAdminReq{IncludeStorage: true, Targets: []types.DatabaseAdminTarget{target}})
	if err != nil || len(result.Databases) != 1 {
		return types.DatabaseStorage{}, unavailable
	}
	db := result.Databases[0]
	if db.DatabaseID != databaseID || db.Name != target.Name || db.Principal != target.Principal || !db.DatabaseExists || !db.PrincipalExists || !db.OwnershipVerified || db.PrincipalShared || db.LastError != "" || db.Storage == nil {
		return types.DatabaseStorage{}, unavailable
	}
	return *db.Storage, nil
}
