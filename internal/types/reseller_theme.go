package types

const (
	PanelThemeDefault = "default"
	PanelThemePlum    = "plum"
	PanelThemeOcean   = "ocean"
)

// ValidPanelTheme accepts only built-in palettes. No CSS or URLs come from
// reseller settings.
func ValidPanelTheme(theme string) bool {
	switch theme {
	case PanelThemeDefault, PanelThemePlum, PanelThemeOcean:
		return true
	}
	return false
}
