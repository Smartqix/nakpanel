package provisioningapi

import (
	"context"
	"github.com/nakroteck/nakpanel/internal/testutil/operationsdb"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInventoryPostgres(t *testing.T) {
	db := operationsdb.New(t)
	keys := NewKeyStore(db)
	key, raw, e := keys.Create(context.Background(), APIKeyCreate{Name: "inventory"})
	if e != nil {
		t.Fatal(e)
	}
	_, other, e := keys.Create(context.Background(), APIKeyCreate{Name: "different"})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec("INSERT INTO billing_accounts(subscription_id,public_id,external_ref,created_by_api_key_id) VALUES(1,'acc_12345678901234567890','owned-record',$1)", key.ID); e != nil {
		t.Fatal(e)
	}
	h := NewHandler(HandlerOptions{DB: db})
	for _, tc := range []struct {
		token, query string
		code         int
		visible      bool
	}{
		{raw, "?limit=1", 200, true}, {raw, "?after=9223372036854775807", 200, false}, {other, "", 200, false}, {"", "", 401, false}, {raw, "?limit=101", 400, false}, {raw, "?after=-1", 400, false}, {raw, "?limit=1&limit=3", 400, false},
	} {
		req := httptest.NewRequest("GET", "/api/v1/accounts"+tc.query, nil)
		req.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.code || strings.Contains(w.Body.String(), "owned-record") != tc.visible {
			t.Fatalf("%s: %d %s", tc.query, w.Code, w.Body.String())
		}
	}
}
