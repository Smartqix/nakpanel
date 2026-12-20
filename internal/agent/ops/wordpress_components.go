package ops

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/nakroteck/nakpanel/internal/types"
)

var wordpressPackageLocale = regexp.MustCompile(`(?m)^Package language:[ \t]+([a-zA-Z]{2,3}(?:[_-][a-zA-Z0-9]{2,12}){0,3})[ \t]*\r?$`)
var wordpressPackageVersion = regexp.MustCompile(`(?m)^WordPress version:[ \t]+([0-9.]+)[ \t]*\r?$`)

// The operation is fixed at both boundaries. Never pass arbitrary WP-CLI
// switches, URLs, PHP, package paths or version requests to the tenant CLI.
func (p *WordPressProvisioner) changeWordPressComponent(ctx context.Context, req types.WordPressOperationReq) (types.WordPressOperationResult, error) {
	var result types.WordPressOperationResult
	if !req.Action.ValidComponentTarget(req.TargetType, req.TargetSlug, req.RequestedVersion) || req.Credentials != nil || req.Removal != nil || req.Maintenance {
		return result, errors.New("invalid WordPress component request")
	}
	if _, err := p.requireInstalled(req.Site); err != nil {
		return result, err
	}
	kind := string(req.TargetType)
	var args []string
	switch req.Action {
	case types.WordPressActionRepairCore:
		// Resolve the package locale from the installed distribution, which
		// can differ from the administrator's language preference.
		details, err := p.runWP(ctx, req.Site, "core", "version", "--extra")
		version, locale := wordpressPackageVersion.FindSubmatch(details), wordpressPackageLocale.FindSubmatch(details)
		if err != nil || len(version) != 2 || string(version[1]) != req.RequestedVersion || len(locale) != 2 {
			return result, errors.New("cannot confirm installed WordPress version and package language. Refresh the inventory before repair")
		}
		args = []string{"core", "download", "--version=" + req.RequestedVersion, "--locale=" + string(locale[1]), "--skip-content", "--force"}
		result.Output = "Reinstalled WordPress " + req.RequestedVersion + " and verified core checksums"
	default:
		current, err := p.componentList(ctx, req.Site, kind)
		if err != nil {
			return result, errors.New("cannot confirm installed WordPress components")
		}
		state := ""
		for _, c := range current {
			if c.Slug == req.TargetSlug {
				state = c.Status
				if state == "" {
					return result, errors.New("unknown WordPress component state")
				}
				break
			}
		}
		action := string(req.Action)
		switch req.Action {
		case types.WordPressActionAddComponent:
			if state != "" {
				return result, errors.New("component already installed. Refresh inventory to manage it")
			}
			action = "install"
			result.Output = "Installed " + req.TargetSlug + " from WordPress.org"
		case types.WordPressActionActivate:
			if state != "inactive" {
				return result, errors.New("only inactive components can be activated. Refresh the inventory")
			}
			result.Output = "Activated " + req.TargetSlug
		case types.WordPressActionDeactivate:
			if state != "active" {
				return result, errors.New("only active plugins can be deactivated. Refresh the inventory")
			}
			result.Output = "Deactivated " + req.TargetSlug
		}
		args = []string{kind, action, req.TargetSlug}
	}
	if _, err := p.runWP(ctx, req.Site, args...); err != nil {
		return types.WordPressOperationResult{}, errors.New("WordPress operation failed. Check compatibility and refresh the inventory before retrying")
	}
	result.Action, result.Changed = req.Action, true
	return result, nil
}

func componentChangeVerified(req types.WordPressOperationReq, result types.WordPressOperationResult) bool {
	if req.Action.SubsiteAction() {
		sub, ok := result.Inventory.Subsite(req.TargetSlug)
		return ok && sub.Archived == (req.Action == types.WordPressActionArchiveSubsite)
	}
	if req.Action == types.WordPressActionRepairCore {
		return result.Inventory.CoreVersion == req.RequestedVersion && result.Security.CoreChecksumsValid
	}
	items := result.Inventory.Plugins
	if req.TargetType == types.WordPressTargetTheme {
		items = result.Inventory.Themes
	}
	for _, c := range items {
		if c.Slug == req.TargetSlug {
			if req.Action == types.WordPressActionActivate {
				return c.Status == "active"
			}
			return c.Status == "inactive" && strings.TrimSpace(c.Version) != ""
		}
	}
	return false
}

func pinnedUpdateAvailable(req types.WordPressOperationReq, items []types.WordPressComponent) bool {
	for _, item := range items {
		if item.Slug == req.TargetSlug && item.UpdateVersion == req.RequestedVersion && item.MaintenanceEligible() {
			return true
		}
	}
	return false
}

func pinnedUpdateVerified(req types.WordPressOperationReq, result types.WordPressOperationResult) bool {
	if !result.Security.CoreChecksumsValid {
		return false
	}
	items := result.Inventory.Plugins
	if req.TargetType == types.WordPressTargetTheme {
		items = result.Inventory.Themes
	}
	for _, item := range items {
		if item.Slug == req.TargetSlug && item.Version == req.RequestedVersion && item.Status == "active" {
			return true
		}
	}
	return false
}
