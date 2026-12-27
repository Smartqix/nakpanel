package panelhttp

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/provision"
	"github.com/nakroteck/nakpanel/internal/control/quota"
	"github.com/nakroteck/nakpanel/internal/types"
)

func TestFormErrorsNameTheFieldAndHideInternals(t *testing.T) {
	for _, test := range []struct {
		err           error
		field, phrase string
	}{
		{errors.New("domain must be a fully qualified name"), "domain", "example.com"},
		{fmt.Errorf("guard site entitlement: %w", provision.ErrDomainTaken), "domain", "already hosted"},
		{errors.New("mailbox password must be at least 12 characters"), "password", "at least 12"},
		{&types.InputError{Field: "email", Message: "Enter an email address."}, "email", "Enter an email"},
		{errors.New(`ERROR: duplicate key value violates unique constraint "customers_email_lower_idx" (SQLSTATE 23505)`), "email", "already uses this email"},
		{errors.New(`ERROR: deadlock detected (SQLSTATE 40P01)`), "", "Nothing was saved"},
		{fmt.Errorf("%w: domains 1 / 1", quota.ErrExceeded), "", "allows 1 website"},
		{fmt.Errorf("%w: databases 2 / 2", quota.ErrExceeded), "", "allows 2 databases and 2 are in use"},
		{fmt.Errorf("%w: databases 0 / 0", quota.ErrExceeded), "", "does not include databases"},
		{fmt.Errorf("%w: backup storage 5368709120 / 5368709120 bytes", quota.ErrExceeded), "", "Backup storage is full"},
	} {
		field, message := explainFormError("Could not save", test.err)
		if field != test.field || !strings.Contains(message, test.phrase) {
			t.Errorf("%v => field %q, message %q", test.err, field, message)
		}
		if strings.Contains(message, "SQLSTATE") || strings.Contains(message, "quota exceeded") {
			t.Errorf("%v leaked internals: %q", test.err, message)
		}
	}
	if refusedAccess(provision.ErrDomainTaken) || !refusedAccess(fmt.Errorf("x: %w", provision.ErrForbidden)) {
		t.Error("a taken name must stay a correctable mistake, and other access refusals must not")
	}
}
