package provisioningapi

import (
	"net/http"
	"strconv"
)

// The account index only lists accounts enrolled by this key. The cursor
// follows the immutable row ID, so cancellations cannot shift subsequent pages.
func (h *Handler) handleIndex(w http.ResponseWriter, r *http.Request, requestID string) {
	key := r.Context().Value(apiKeyContext).(APIKey)
	q := r.URL.Query()
	parse := func(name string, fallback int64) int64 {
		if !q.Has(name) {
			return fallback
		}
		v, e := strconv.ParseInt(q.Get(name), 10, 64)
		if e != nil || len(q[name]) != 1 {
			return -1
		}
		return v
	}
	limit, after := parse("limit", 25), parse("after", 0)
	if after < 0 || limit < 1 || limit > 100 {
		writeAPIError(w, 400, "invalid_page", "Choose a limit from 1 to 100 and a nonnegative cursor.", requestID, nil)
		return
	}
	rows, err := h.opts.DB.QueryContext(r.Context(), `SELECT b.id,b.public_id,b.external_ref,s.status,b.provisioning_state,COALESCE(site.domain,''),b.over_limit
 FROM billing_accounts b JOIN subscriptions s ON s.id=b.subscription_id
 LEFT JOIN sites site ON site.id=b.primary_site_id
 WHERE b.created_by_api_key_id=$1 AND b.id>$2 ORDER BY b.id LIMIT $3`, key.ID, after, limit+1)
	fail := func() { writeAPIError(w, 500, "internal_error", "Could not read account inventory.", requestID, nil) }
	if err != nil {
		fail()
		return
	}
	defer rows.Close()
	accounts := make([]map[string]any, 0, limit)
	var next *int64
	for rows.Next() {
		if int64(len(accounts)) == limit {
			next = &after
			break
		}
		var id, external, life, state, domain string
		var over bool
		if rows.Scan(&after, &id, &external, &life, &state, &domain, &over) != nil {
			fail()
			return
		}
		accounts = append(accounts, map[string]any{"id": id, "external_ref": external, "status": combinedStatus(life, state), "primary_domain": domain, "over_limit": over})
	}
	if rows.Err() != nil {
		fail()
		return
	}
	writeJSON(w, 200, map[string]any{"accounts": accounts, "next_after": next})
}
