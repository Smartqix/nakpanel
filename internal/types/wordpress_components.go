package types

import "regexp"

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
	case WordPressActionUpdate, WordPressActionAddComponent, WordPressActionActivate, WordPressActionDeactivate, WordPressActionRepairCore:
		return true
	}
	return false
}

func (a WordPressAction) ValidComponentTarget(target WordPressTargetType, slug, version string) bool {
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
