package ops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/nakroteck/nakpanel/internal/types"
)

// The only mutable module is the packaged APCu extension. No client-provided
// package, path, module, INI content or service unit is passed to a command.
var phpModuleLock sync.Mutex

func (m *ManagedOperations) controlAPCu(ctx context.Context, req types.ControlManagedServiceReq, d PHPRuntimeDescriptor) (types.ControlManagedServiceResult, error) {
	var result types.ControlManagedServiceResult
	osData, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return result, err
	}
	identity := map[string]string{}
	for line := range strings.SplitSeq(string(osData), "\n") {
		key, value, _ := strings.Cut(line, "=")
		identity[key] = strings.Trim(value, "\"'")
	}
	if identity["ID"] != "ubuntu" || identity["VERSION_ID"] != "26.04" || identity["VERSION_CODENAME"] != "resolute" {
		return result, errors.New("PHP extension management requires Ubuntu 26.04")
	}
	if _, err := os.Stat("/etc/nakpanel/platform.json"); err != nil {
		return result, errors.New("installed PHP profile is required")
	}
	if d.Provider != "distro" || d.Validate() != nil || req.ServiceID != "php-"+d.Version || !containsExact([]string{"8.3", "8.4", "8.5", "8.6"}, d.Version) {
		return result, errors.New("unsupported PHP extension target")
	}
	if !phpModuleLock.TryLock() {
		return result, errors.New("PHP extension management already in progress")
	}
	defer phpModuleLock.Unlock()
	if m.services == nil {
		return result, errors.New("PHP service inspection is unavailable")
	}
	states, err := m.services.InspectManagedServices(ctx, types.InspectManagedServicesReq{ServiceIDs: []string{req.ServiceID}})
	if err != nil || len(states) != 1 || !states[0].Available || states[0].ActiveState != "active" {
		return result, errors.New("PHP-FPM must be active")
	}
	result = types.ControlManagedServiceResult{ServiceID: req.ServiceID, Action: req.Action, Before: states[0]}
	started := time.Now()
	changed, err := m.setAPCu(ctx, d, req.Action == "enable_apcu")
	if err != nil {
		return result, err
	}
	result.Changed = changed
	result.DurationMS = time.Since(started).Milliseconds()
	result.Validation = "passed"
	return result, nil
}

// Identify dedicated pools by their running systemd definition. Ignore stopped
// sites and other versions. Never pass a unit name from an unvalidated listing.
func (m *ManagedOperations) apcuUnits(ctx context.Context, d PHPRuntimeDescriptor) ([]string, error) {
	units := []string{"php" + d.Version + "-fpm.service"}
	out, err := m.runner.Run(ctx, "systemctl", "list-units", "--state=running", "--plain", "--no-legend", "--no-pager", "nakpanel-php-fpm@*.service")
	if err != nil {
		return nil, fmt.Errorf("list dedicated PHP pools: %w", err)
	}
	for line := range strings.SplitSeq(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		unit := fields[0]
		if !sitePHPServiceRE.MatchString(unit) {
			return nil, errors.New("invalid dedicated PHP unit")
		}
		command, err := m.runner.Run(ctx, "systemctl", "show", "--property=ExecStart", "--value", unit)
		if err != nil || len(command) == 0 {
			return nil, errors.New("inspect dedicated PHP pool")
		}
		if strings.Contains(string(command), "path="+d.FPMPath+" ;") {
			units = append(units, unit)
		}
	}
	return units, nil
}

func (m *ManagedOperations) checkAPCu(ctx context.Context, d PHPRuntimeDescriptor) (bool, error) {
	var enabled bool
	for i, bin := range []string{d.CLIPath, d.FPMPath} {
		out, err := m.runner.Run(ctx, bin, "-m")
		modules := strings.Split(string(out), "\n")
		if err != nil || len(missingPHPExtensions(modules)) != 0 {
			return false, errors.New("required PHP modules unavailable")
		}
		state := containsFold(modules, "apcu")
		if i > 0 && enabled != state {
			return false, errors.New("CLI and FPM APCu settings disagree")
		}
		enabled = state
	}
	if _, err := m.runner.Run(ctx, d.FPMPath, "-t"); err != nil {
		return false, errors.New("PHP-FPM configuration failed validation")
	}
	return enabled, nil
}

func (m *ManagedOperations) setAPCu(ctx context.Context, d PHPRuntimeDescriptor, enable bool) (bool, error) {
	previous, err := m.checkAPCu(ctx, d)
	if err != nil || previous == enable {
		return false, err
	}
	units, err := m.apcuUnits(ctx, d)
	if err != nil {
		return false, err
	}
	restarted := false
	apply := func(ctx context.Context, state bool) error {
		tool := "/usr/sbin/phpdismod"
		if state {
			tool = "/usr/sbin/phpenmod"
		}
		for _, sapi := range []string{"cli", "fpm"} {
			if _, err := m.runner.Run(ctx, tool, "-v", d.Version, "-s", sapi, "apcu"); err != nil {
				return fmt.Errorf("configure APCu for %s: %w", sapi, err)
			}
		}
		observed, err := m.checkAPCu(ctx, d)
		if err != nil {
			return err
		}
		if observed != state {
			return errors.New("APCu configuration did not take effect")
		}
		if state == previous && !restarted {
			return nil
		}
		restarted = true
		if _, err := m.runner.Run(ctx, "systemctl", append([]string{"try-restart"}, units...)...); err != nil {
			return fmt.Errorf("restart PHP pools: %w", err)
		}
		for _, unit := range units {
			if _, err := m.runner.Run(ctx, "systemctl", "is-active", "--quiet", unit); err != nil {
				return fmt.Errorf("PHP pool %s is not active", unit)
			}
		}
		return nil
	}
	if err := apply(ctx, enable); err != nil {
		rollback, cancel := context.WithTimeout(context.WithoutCancel(ctx), 90*time.Second)
		defer cancel()
		if undo := apply(rollback, previous); undo != nil {
			return false, fmt.Errorf("%w; APCu rollback failed: %v", err, undo)
		}
		return false, fmt.Errorf("%w; restored previous APCu state", err)
	}
	return true, nil
}
