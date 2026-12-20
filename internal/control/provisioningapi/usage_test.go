package provisioningapi

import (
	"context"
	"github.com/DATA-DOG/go-sqlmock"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestUsageRestrictedToEnrollingKey(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	h := &Handler{opts: HandlerOptions{DB: db}}
	for _, tc := range []struct {
		key      int64
		offset   time.Duration
		complete bool
		want     int
	}{
		{9, -time.Minute, true, 200}, {10, -time.Minute, true, 404}, {9, -31 * time.Minute, true, 409}, {9, -time.Minute, false, 409}, {9, time.Minute, true, 409},
	} {
		rows := sqlmock.NewRows(strings.Fields("id ref reseller domain status provision over diskLimit transferLimit collected complete disk transfer"))
		if tc.key == 9 {
			rows.AddRow("acc_123", "whmcs-demo-42", nil, "shop.test", "active", "ready", false, 100, 0, time.Now().UTC().Add(tc.offset), tc.complete, 3145728, 1048576)
		}
		mock.ExpectQuery(`WHERE b.created_by_api_key_id=\$1 AND \(b.public_id=\$2 OR b.external_ref=\$2\)`).WithArgs(tc.key, "whmcs-demo-42").WillReturnRows(rows)
		r := httptest.NewRequest("GET", "/api/v1/accounts/whmcs-demo-42/usage", nil)
		r = r.WithContext(context.WithValue(r.Context(), apiKeyContext, APIKey{ID: tc.key}))
		w := httptest.NewRecorder()
		h.serveAuthenticated(&apiRecorder{ResponseWriter: w}, r, "req")
		if w.Code != tc.want || strings.Contains(w.Body.String(), `"disk_bytes":3145728`) != (tc.want == 200) {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
