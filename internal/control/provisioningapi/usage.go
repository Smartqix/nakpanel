package provisioningapi

import (
	"database/sql"
	"errors"
	"net/http"
	"time"
)

// Usage exports are explicitly scoped to the enrolling billing key. Return no
// measurements for a missing, partial, future-dated or stale snapshot.
func (h *Handler) handleUsage(w http.ResponseWriter, r *http.Request, ref, requestID string) {
	key := r.Context().Value(apiKeyContext).(APIKey)
	var id, external, domain, life, state string
	var reseller sql.NullInt64
	var collected sql.NullTime
	var complete, over bool
	var disk, traffic, diskLimit, trafficLimit int64
	err := h.opts.DB.QueryRowContext(r.Context(), `SELECT b.public_id,b.external_ref,b.provider_reseller_id,COALESCE(site.domain,''),sub.status,b.provisioning_state,b.over_limit,
 e.disk_mb,e.bandwidth_mb,u.collected_at,COALESCE(u.is_complete,false),COALESCE(u.disk_bytes,0),COALESCE(u.traffic_bytes,0)
 FROM billing_accounts b JOIN subscriptions sub ON sub.id=b.subscription_id
 JOIN subscription_entitlements e ON e.subscription_id=sub.id
 LEFT JOIN sites site ON site.id=b.primary_site_id
 LEFT JOIN subscription_usage_current u ON u.subscription_id=sub.id
 WHERE b.created_by_api_key_id=$1 AND (b.public_id=$2 OR b.external_ref=$2)
 ORDER BY (b.public_id=$2) DESC LIMIT 1`, key.ID, ref).Scan(&id, &external, &reseller, &domain, &life, &state, &over, &diskLimit, &trafficLimit, &collected, &complete, &disk, &traffic)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeAPIError(w, 404, "account_not_found", "No account for this provisioning key.", requestID, nil)
	case err != nil:
		writeAPIError(w, 500, "internal_error", "Could not read usage.", requestID, nil)
	case !complete || !collected.Valid || collected.Time.After(time.Now()) || time.Since(collected.Time) > 30*time.Minute || disk < 0 || traffic < 0:
		writeAPIError(w, 409, "usage_unavailable", "A complete, recent usage snapshot is required.", requestID, nil)
	default:
		writeJSON(w, 200, map[string]any{
			"id": id, "external_ref": external, "provider": providerRef(providerValue(reseller)), "primary_domain": domain, "status": combinedStatus(life, state), "over_limit": over,
			"disk_bytes": disk, "bandwidth_bytes": traffic, "disk_limit_mb": diskLimit, "bandwidth_limit_mb": trafficLimit, "collected_at": collected.Time.UTC(),
		})
	}
}
