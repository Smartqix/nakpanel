package ops

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/nakroteck/nakpanel/internal/types"
)

type apcuRunner struct {
	enabled  bool
	fail     bool
	mismatch bool
	badUnit  bool
	changes  []string
}

func (r *apcuRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	cmd := name + " " + strings.Join(args, " ")
	switch cmd {
	case "/usr/bin/php8.6 -m", "/usr/sbin/php-fpm8.6 -m":
		list := strings.Join(requiredPHPExtensions, "\n")
		if r.enabled && !(r.mismatch && strings.Contains(name, "fpm")) {
			list += "\napcu"
		}
		return []byte(list), nil
	case "/usr/sbin/php-fpm8.6 -t":
		return nil, nil
	case "systemctl list-units --state=running --plain --no-legend --no-pager nakpanel-php-fpm@*.service":
		if r.badUnit {
			return []byte("other.service loaded active running"), nil
		}
		return []byte("nakpanel-php-fpm@1.service loaded active running\nnakpanel-php-fpm@2.service loaded active running"), nil
	case "systemctl show --property=ExecStart --value nakpanel-php-fpm@1.service":
		return []byte("{ path=/usr/sbin/php-fpm8.6 ; argv[]=... }"), nil
	case "systemctl show --property=ExecStart --value nakpanel-php-fpm@2.service":
		return []byte("{ path=/usr/sbin/php-fpm8.5 ; argv[]=... }"), nil
	case "/usr/sbin/phpdismod -v 8.6 -s cli apcu", "/usr/sbin/phpdismod -v 8.6 -s fpm apcu":
		r.enabled = false
	case "/usr/sbin/phpenmod -v 8.6 -s cli apcu", "/usr/sbin/phpenmod -v 8.6 -s fpm apcu":
		r.enabled = true
	case "systemctl try-restart php8.6-fpm.service nakpanel-php-fpm@1.service":
		if r.fail {
			r.fail = false
			return nil, errors.New("restart failed")
		}
	case "systemctl is-active --quiet php8.6-fpm.service", "systemctl is-active --quiet nakpanel-php-fpm@1.service":
		return nil, nil
	default:
		return nil, errors.New("unexpected command " + cmd)
	}
	r.changes = append(r.changes, cmd)
	return nil, nil
}

func TestAPCuChangesScopedToVersionAndRollback(t *testing.T) {
	r := &apcuRunner{enabled: true}
	m := NewManagedOperations(ManagedOperationsOptions{Runner: r})
	d := distroPHPRuntime("8.6")
	for _, target := range []bool{false, true} {
		changed, err := m.setAPCu(t.Context(), d, target)
		if err != nil || !changed || r.enabled != target || len(r.changes) != 3 {
			t.Fatal(err, r)
		}
		r.changes = nil
		if changed, err = m.setAPCu(t.Context(), d, target); err != nil || changed || len(r.changes) != 0 {
			t.Fatal(err, r)
		}
	}
	r.fail = true
	if _, err := m.setAPCu(t.Context(), d, false); err == nil || !strings.Contains(err.Error(), "restored previous") || !r.enabled {
		t.Fatal(err, r)
	}
	r.changes = nil
	r.mismatch = true
	if _, err := m.setAPCu(t.Context(), d, false); err == nil || len(r.changes) != 0 {
		t.Fatal(err, r)
	}
	r.mismatch = false
	r.badUnit = true
	if _, err := m.setAPCu(t.Context(), d, false); err == nil || len(r.changes) != 0 {
		t.Fatal(err, r)
	}
	for _, bad := range []types.ControlManagedServiceReq{{ServiceID: "php-8.5", Action: "disable_redis"}, {ServiceID: "web", Action: "enable_apcu"}, {ServiceID: "php-8.7", Action: "disable_apcu"}} {
		bad.OperationID = "op-test"
		if _, err := m.ControlManagedService(t.Context(), bad); err == nil || len(r.changes) != 0 {
			t.Fatal("unregistered extension action accepted")
		}
	}
}
