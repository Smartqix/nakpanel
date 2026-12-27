package panelhttp

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/control/provision"
)

func TestWebsitePolicyMessageSaysWhatToDo(t *testing.T) {
	for _, err := range []error{provision.ErrForbidden, fmt.Errorf("plan: %w", sql.ErrNoRows)} {
		if got := websitePolicyMessage(err); !strings.Contains(got, "Choose another one") {
			t.Errorf("%v gives %q", err, got)
		}
	}
	if got := websitePolicyMessage(errors.New("dial tcp: refused")); !strings.Contains(got, "Nothing was created") || strings.Contains(got, "dial") {
		t.Errorf("an unreadable policy gives %q", got)
	}
}
