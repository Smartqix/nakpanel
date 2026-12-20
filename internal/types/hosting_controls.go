package types

// AllowsRuntime also gates starts, rollback and disaster recovery. Enabling a
// runtime on the server alone must never grant it to every tenant.
func (p HostingPermissionPolicy) AllowsRuntime(runtime string) bool {
	switch runtime {
	case "node":
		return p.NodeJS
	case "python":
		return p.Python
	default:
		return false
	}
}

func ValidRequestFilter(v string) bool { return RequestFilterStrength(v) >= 0 }
func RequestFilterStrength(v string) int {
	switch v {
	case "", "off":
		return 0
	case "standard":
		return 1
	case "waf":
		return 3
	case "strict":
		return 2
	default:
		return -1
	}
}
