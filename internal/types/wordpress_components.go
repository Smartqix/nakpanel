package types

import (
	"regexp"
	"strconv"
	"strings"
)

const (
	WordPressActionAddComponent WordPressAction = "add_component"
	WordPressActionActivate     WordPressAction = "activate"
	WordPressActionDeactivate   WordPressAction = "deactivate"
	WordPressActionRepairCore   WordPressAction = "repair_core"
)

// WP-CLI also accepts archives, URLs, and local paths. Only accept a single
// directory slug. Existing plugins can have dots or underscores in their name.
var directorySlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,127}$`)
var installedSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
var stableWordPressVersion = regexp.MustCompile(`^[0-9]{1,3}\.[0-9]{1,3}(\.[0-9]{1,3})?$`)

func (a WordPressAction) NeedsRecoveryPoint() bool {
	switch a {
	case WordPressActionArchiveSubsite, WordPressActionUnarchiveSubsite, WordPressActionUpdate, WordPressActionAddComponent, WordPressActionActivate, WordPressActionDeactivate, WordPressActionRepairCore:
		return true
	}
	return false
}

func (a WordPressAction) ValidComponentTarget(target WordPressTargetType, slug, version string) bool {
	if a.SubsiteAction() {
		return target == WordPressTargetSubsite && version == "" && ValidWordPressSubsiteTarget(slug)
	}
	if a == WordPressActionRepairCore {
		return target == WordPressTargetCore && slug == "" && stableWordPressVersion.MatchString(version)
	}
	if version != "" || (target != WordPressTargetPlugin && target != WordPressTargetTheme) {
		return false
	}
	switch a {
	case WordPressActionAddComponent:
		return directorySlug.MatchString(slug)
	case WordPressActionActivate:
		return installedSlug.MatchString(slug)
	case WordPressActionDeactivate:
		return target == WordPressTargetPlugin && installedSlug.MatchString(slug)
	}
	return false
}

// MaintenanceEligible allows increasing stable versions in the same major
// series. Only directory slugs and active, manually managed components qualify.
func (c WordPressComponent) MaintenanceEligible() bool {
	if !directorySlug.MatchString(c.Slug) || c.Status != "active" || c.Update != "available" || c.AutoUpdate != "off" ||
		!stableWordPressVersion.MatchString(c.Version) || !stableWordPressVersion.MatchString(c.UpdateVersion) {
		return false
	}
	current, next := strings.Split(c.Version, "."), strings.Split(c.UpdateVersion, ".")
	if current[0] != next[0] || current[0] == "0" {
		return false
	}
	for n := 1; n <= 2; n++ {
		a, b := 0, 0
		if n < len(current) {
			a, _ = strconv.Atoi(current[n])
		}
		if n < len(next) {
			b, _ = strconv.Atoi(next[n])
		}
		if a != b {
			return b > a
		}
	}
	return false
}
