package web

import (
	"slices"
	"strings"

	"github.com/nakroteck/nakpanel/internal/types"
)

// domainTool names one website tool. The website bar, its phone menu, website
// cards, the deployment checklist and the command palette all use these names.
type domainTool struct{ Key, Label, Icon string }

type domainToolGroup struct {
	Title string
	Tools []domainTool
}

// domainToolGroups is the only list of website tools. The first group is always
// visible in the bar; the others open under More, in this order.
var domainToolGroups = []domainToolGroup{
	{"Everyday", []domainTool{
		{"overview", "Overview", "home"},
		{"wordpress", "WordPress Toolkit", "layers"},
		{"files", "Files", "folder"},
		{"databases", "Databases", "database"},
		{"mail", "Mail", "mail"},
		{"php", "PHP", "file-code"},
		{"dns", "DNS", "network"},
		{"ssl", "SSL/TLS", "shield-check"},
		{"backups", "Backups", "archive"},
		{"logs", "Logs", "activity"},
	}},
	{"Website settings", []domainTool{
		{"hosting", "Hosting settings", "server"},
		{"access", "FTP & SFTP", "terminal"},
		{"scheduled-tasks", "Scheduled tasks", "calendar-clock"},
		{"statistics", "Statistics", "chart"},
	}},
	{"Apps and code", []domainTool{
		{"applications", "Applications", "package-open"},
		{"git", "Git", "git-branch"},
		{"staging", "Staging", "copy"},
	}},
	{"Performance and API", []domainTool{
		{"redis", "Valkey cache", "zap"},
		{"api", "API & webhooks", "file-code"},
	}},
}

func domainToolLabel(key string) string {
	if key == "mail-imports" {
		key = "mail"
	}
	for _, group := range domainToolGroups {
		for _, tool := range group.Tools {
			if tool.Key == key {
				return tool.Label
			}
		}
	}
	return "Overview"
}

// domainToolsFor keeps the shared order and names, and leaves out only tools
// this website can never use. A tool the plan blocks stays, and explains itself.
func domainToolsFor(delivery types.WebDelivery, files bool) []domainToolGroup {
	allowed := delivery.DomainTools(files)
	groups := make([]domainToolGroup, 0, len(domainToolGroups))
	for _, group := range domainToolGroups {
		var tools []domainTool
		for _, tool := range group.Tools {
			if tool.Key == "files" && !files || delivery.Mode != "" && !slices.Contains(allowed, tool.Key) {
				continue
			}
			tools = append(tools, tool)
		}
		if len(tools) > 0 {
			groups = append(groups, domainToolGroup{group.Title, tools})
		}
	}
	return groups
}

func domainMoreActive(groups []domainToolGroup, current string) string {
	for _, group := range groups {
		for _, tool := range group.Tools {
			if domainTabActive(current, tool.Key) != "" {
				return "is-active"
			}
		}
	}
	return ""
}

func domainToolKeys(groups []domainToolGroup) string {
	var keys []string
	for _, group := range groups {
		for _, tool := range group.Tools {
			keys = append(keys, tool.Key)
		}
	}
	return strings.Join(keys, " ")
}
