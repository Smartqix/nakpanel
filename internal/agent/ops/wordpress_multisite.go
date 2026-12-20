package ops

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"

	"github.com/nakroteck/nakpanel/internal/types"
)

var errWordPressNetwork = errors.New("cannot confirm a single WordPress network using simple subdirectories on this domain")

func networkConfig(root string) bool {
	config, err := readWordPressConfig(filepath.Join(root, "wp-config.php"))
	return err == nil && bytes.Contains(config, []byte("MULTISITE"))
}

// WP-CLI can return database IDs and flags as JSON numbers or decimal strings.
// Refuse partial or ambiguous inventories, mixed domains and network aliases.
func parseNetworkSites(data []byte, domain string) ([]types.WordPressSubsite, error) {
	var rows []struct {
		ID       json.Number `json:"blog_id"`
		Network  json.Number `json:"site_id"`
		Domain   string      `json:"domain"`
		Path     string      `json:"path"`
		Archived json.Number `json:"archived"`
		Spam     json.Number `json:"spam"`
		Deleted  json.Number `json:"deleted"`
	}
	if json.Unmarshal(data, &rows) != nil || len(rows) == 0 || len(rows) > types.MaxWordPressNetworkSites {
		return nil, errWordPressNetwork
	}
	seen := map[int64]bool{}
	paths := map[string]bool{}
	sites := make([]types.WordPressSubsite, 0, len(rows))
	for _, row := range rows {
		id, e := row.ID.Int64()
		site := types.WordPressSubsite{ID: id, Path: row.Path, Archived: row.Archived == "1"}
		if e != nil || id <= 0 || row.Network != "1" || row.Domain != domain || seen[id] || paths[row.Path] ||
			(row.Archived != "0" && row.Archived != "1") || row.Deleted != "0" || row.Spam != "0" ||
			(id == 1 && (row.Path != "/" || site.Archived)) || (id != 1 && site.Target() == "") {
			return nil, errWordPressNetwork
		}
		seen[id], paths[row.Path] = true, true
		sites = append(sites, site)
	}
	if !seen[1] {
		return nil, errWordPressNetwork
	}
	return sites, nil
}

func networkListArgs(spec types.WordPressSiteSpec) []string {
	return []string{"site", "list", "--url=" + wordpressInstallURL(spec), "--skip-plugins", "--skip-themes",
		"--number=" + strconv.Itoa(types.MaxWordPressNetworkSites+1), "--fields=blog_id,site_id,domain,path,archived,spam,deleted", "--format=json"}
}

func (p *WordPressProvisioner) networkSites(ctx context.Context, spec types.WordPressSiteSpec) ([]types.WordPressSubsite, error) {
	if !spec.Policy.Permissions.WordPressMultisite {
		return nil, errWordPressNetwork
	}
	data, err := p.runWP(ctx, spec, networkListArgs(spec)...)
	if err != nil {
		return nil, errWordPressNetwork
	}
	return parseNetworkSites(data, spec.Domain)
}

func (p *WordPressProvisioner) changeWordPressSubsite(ctx context.Context, req types.WordPressOperationReq) (types.WordPressOperationResult, error) {
	policy := req.Site.Policy
	var result types.WordPressOperationResult
	if !req.Action.SubsiteAction() || !req.Action.ValidComponentTarget(req.TargetType, req.TargetSlug, req.RequestedVersion) ||
		req.Credentials != nil || req.Removal != nil || req.Maintenance || !policy.Permissions.WordPressMultisite ||
		!policy.Permissions.Backups || !policy.Backups.Enabled || policy.Resources.MaxBackups == 0 || !wordpressDBRE.MatchString(req.NetworkDatabase) {
		return result, errors.New("invalid WordPress network operation or insufficient plan permissions")
	}
	root, err := p.requireInstalled(req.Site)
	if err != nil || !networkConfig(root) || !matchingWordPressInstall(root, req.NetworkDatabase) {
		return result, errors.New("cannot confirm the backed-up WordPress network database")
	}
	sites, err := p.networkSites(ctx, req.Site)
	if err != nil {
		return result, err
	}
	inv := types.WordPressInventory{Multisite: true, Sites: sites}
	sub, ok := inv.Subsite(req.TargetSlug)
	if !ok || sub.Archived != (req.Action == types.WordPressActionUnarchiveSubsite) {
		return result, errors.New("WordPress subsite changed. Refresh inventory before retrying")
	}
	verb := "archive"
	result.Output = "Archived subsite " + sub.Path
	if sub.Archived {
		verb = "unarchive"
		result.Output = "Restored access to subsite " + sub.Path
	}
	if _, err = p.runWP(ctx, req.Site, "site", verb, strconv.FormatInt(sub.ID, 10), "--url="+wordpressInstallURL(req.Site), "--skip-plugins", "--skip-themes"); err != nil {
		return types.WordPressOperationResult{}, errors.New("WordPress subsite change failed. Refresh inventory and review the recovery backup")
	}
	result.Action, result.Changed = req.Action, true
	return result, nil
}
