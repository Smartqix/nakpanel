package web

import (
	"strings"

	controlphpapp "github.com/nakroteck/nakpanel/internal/control/phpapp"
	"github.com/nakroteck/nakpanel/internal/types"
)

func laravelEnvironmentState(environment []types.PHPEnvironmentVariable, name string) string {
	for _, entry := range environment {
		if entry.Name != name {
			continue
		}
		if entry.SecretID > 0 {
			return "Secret set"
		}
		if entry.Value == "" {
			return "Empty"
		}
		if name == "APP_KEY" {
			return "Move to a secret"
		}
		if name == "APP_DEBUG" && !strings.EqualFold(entry.Value, "false") && entry.Value != "0" {
			return "Check before going live"
		}
		return "Configured"
	}
	return "Unset"
}

func laravelWorkerState(workers []types.PHPWorker, command string) string {
	for _, w := range workers {
		if w.Script == "artisan" && len(w.Arguments) > 0 && w.Arguments[0] == command {
			if w.LastError != "" {
				return "Needs attention"
			}
			if w.ObservedState != "" {
				return w.ObservedState
			}
			return "Pending"
		}
	}
	return "Not configured"
}

func laravelRouteCacheAvailable(w controlphpapp.Workspace) bool {
	spec := w.Application
	spec.Policy = w.Policy
	return spec.AllowsLaravelRouteCache() && laravelEnvironmentState(w.Environment, "APP_ROUTES_CACHE") == "Unset"
}
