package maintenance

import (
	"context"
	"github.com/DATA-DOG/go-sqlmock"
	"testing"
)

func TestRenewalRechecksEligibilityAndSkipsConcurrentJobs(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	mock.ExpectQuery("SELECT id FROM users").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(99))
	mock.ExpectQuery("SELECT site.id FROM sites site .*site.removal_state='none'.*site.tls_auto_renew=true.*e.allow_tls=true ORDER BY site.id").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow(7).AddRow(8).AddRow(9)).RowsWillBeClosed()
	for _, id := range []int64{7, 8, 9} {
		mock.ExpectBegin()
		rows := sqlmock.NewRows([]string{"id"})
		if id != 9 {
			rows.AddRow(id)
		}
		mock.ExpectQuery("SELECT id FROM sites WHERE id = .* FOR UPDATE").WithArgs(id).WillReturnRows(rows)
		if id != 9 {
			mock.ExpectQuery("SELECT EXISTS .*issue_cert.*install_custom_cert.*retryable").WillReturnRows(sqlmock.NewRows([]string{"active"}).AddRow(id == 7))
		}
		if id == 8 {
			mock.ExpectQuery("SELECT site.username.*site.tls_auto_renew=true.*site.tls_issuer='acme'.*30 days.*e.allow_tls=true AND site.id=").WithArgs(id).WillReturnRows(sqlmock.NewRows([]string{"username", "domain", "php_version", "document_root", "tls_issuer", "subscription_id", "customer_id"}))
		}
		mock.ExpectRollback()
	}
	if err := NewService(db, nil, nil).renewCertificates(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
