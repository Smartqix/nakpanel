package types

import "slices"

// Only the Laravel bootstrap/cache mapping is isolated by release ID. A
// shared parent would let a failed candidate invalidate the active cache.
func (spec PHPApplicationSpec) AllowsLaravelRouteCache() bool {
	return spec.HostingMode == PHPHostingModeManaged && spec.FrameworkProfile == PHPFrameworkLaravel &&
		spec.Policy.Permissions.ComposerCodeExecution && spec.PublicPath == "public" &&
		slices.Contains(spec.SharedPaths, "bootstrap/cache") && !slices.Contains(spec.SharedPaths, "bootstrap")
}
