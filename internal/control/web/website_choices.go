package web

import (
	"encoding/json"

	controlpolicy "github.com/nakroteck/nakpanel/internal/control/policy"
	"github.com/nakroteck/nakpanel/internal/types"
)

type websiteChoice struct{ Kind, Description, Icon string }

func websiteChoices(admin, wordpress bool) []websiteChoice {
	choices := []websiteChoice{{"php", "Upload a PHP site to public_html", "file-code"}}
	if wordpress {
		choices = append(choices, websiteChoice{"wordpress", "Install WordPress with its database", "package-open"})
	}
	choices = append(choices, websiteChoice{"static", "HTML files or a single-page app without PHP", "folder"}, websiteChoice{"git", "Publish PHP code from a repository", "git-branch"}, websiteChoice{"laravel", "Use Git and managed PHP releases", "layers"})
	if admin {
		choices = append(choices, websiteChoice{"node", "Stage app.mjs or a prebuilt ZIP", "file-code"}, websiteChoice{"python", "Stage app.py or a prebuilt ZIP", "file-code"})
	}
	return choices
}

func WebsiteBlock(kind string, p types.HostingPolicy, c types.RuntimeCapabilities) string {
	if !p.Permissions.Hosting || p.Resources.MaxSites == 0 {
		return "This plan does not allow another website."
	}
	switch kind {
	case "node", "python":
		if (kind == "node" && !c.NodeAvailable) || (kind == "python" && !c.PythonAvailable) {
			return siteCreateTitle(kind) + " is unavailable. Check Server components."
		}
		if (kind == "node" && !p.Permissions.NodeJS) || (kind == "python" && !p.Permissions.Python) {
			return "Enable " + siteCreateTitle(kind) + " in Service Plans under Application hosting and check subscription overrides."
		}
		if warnings := nativeLimitWarnings(p.Resources); len(warnings) > 0 {
			return warnings[0] + " Check the resource limits."
		}
	case "wordpress":
		if !p.Permissions.WordPressToolkit || p.Resources.MaxWordPressSites == 0 {
			return "This subscription needs WordPress Toolkit and at least one installation slot. Check the service plan and subscription overrides."
		}
		if !controlpolicy.WordPressDatabaseAllowed(p) {
			return "WordPress needs a MariaDB database and a database user. Check the resource limits."
		}
		if !c.WPCLIAvailable {
			return "WP-CLI is unavailable. Ask the server administrator to check Server components."
		}
	case "git", "laravel":
		if !p.Permissions.Git {
			return "This hosting package does not include Git."
		}
		if kind == "laravel" && (!p.Permissions.ManagedPHPDeployments || !p.Permissions.Composer) {
			return "Laravel needs managed PHP deployments and Composer."
		}
	}
	return ""
}

func websiteBlocks(p *types.HostingPolicy, c types.RuntimeCapabilities, admin bool) string {
	blocks := map[string]string{}
	for _, choice := range websiteChoices(admin, true) {
		if p == nil || p.SchemaVersion == 0 {
			continue
		}
		if reason := WebsiteBlock(choice.Kind, *p, c); reason != "" {
			blocks[choice.Kind] = reason
		}
	}
	encoded, _ := json.Marshal(blocks)
	return string(encoded)
}

func SetupTool(next string) string {
	switch next {
	case "node", "python":
		return "?tab=applications&runtime=" + next
	case "wordpress", "dns", "mail":
		return "?tab=" + next
	case "git", "laravel", "blank", "zip":
		return "?tab=overview&guide=" + next
	}
	return "?tab=overview"
}
