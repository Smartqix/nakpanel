package web

import (
	"strings"
	"time"

	"github.com/nakroteck/nakpanel/internal/control/dashboard"
)

// DeploymentGuide is a navigation hint. It never grants access or starts a job.
func DeploymentGuide(value string) string {
	switch value {
	case "blank", "zip", "git", "laravel", "wordpress":
		return value
	}
	return ""
}

func guideTitle(guide string) string {
	return map[string]string{"blank": "Blank PHP website", "zip": "ZIP upload", "git": "Git deployment", "laravel": "Laravel deployment", "wordpress": "WordPress setup"}[guide]
}

func guideURL(id int64, tool string, view WorkspaceView) string {
	return withGuide(domainToolURL(id, tool, view), id, view)
}

// Only attach a guide to links built for the current website. The ordinary
// overview link deliberately omits it so Close checklist exits the flow.
func withGuide(target string, id int64, view WorkspaceView) string {
	guide := DeploymentGuide(view.DeploymentGuide)
	if guide == "" || id <= 0 || view.DetailID != id {
		return target
	}
	sep := "?"
	if strings.Contains(target, "?") {
		sep = "&"
	}
	return target + sep + "guide=" + guide
}

type launchStep struct{ Title, State, Detail, Tool string }

func launchSteps(item dashboard.Site, data dashboard.Data, actions DashboardActions, v WorkspaceView) []launchStep {
	p, found := sitePolicyView(data.SubscriptionServices.SitePolicies, item.ID)
	perm := p.EffectivePolicy.Permissions
	steps := []launchStep{{"Hosting", item.Status, "PHP " + item.PHPVersion + " · Review runtime and extensions.", "php"}}
	if data.ServiceLoadError != "" || item.Status != "active" || item.DesiredStatus == "suspended" {
		return append(steps, launchStep{"Check hosting", "blocked", "Confirm hosting is active and service settings are available before deploying.", "hosting"})
	}
	switch v.DeploymentGuide {
	case "blank", "zip":
		title, hint := "Add website files", "Upload index.php and public assets into public_html."
		if v.DeploymentGuide == "zip" {
			title = "Upload and extract ZIP"
			hint = "Upload only public files. Choose Extract on the archive, check the destination and remove the ZIP after extraction. Keep secrets out of public_html."
		}
		if actions.CanUseFileManager {
			steps = append(steps, launchStep{title, "manual", hint, "files"})
		} else {
			steps = append(steps, launchStep{title, "blocked", "File Manager is unavailable. Check your access settings.", "access"})
		}
	case "wordpress":
		state := siteOverviewWordPressState(v.WordPress)
		if state == "" {
			state = "review"
		}
		steps = append(steps, launchStep{"WordPress Toolkit", state, "Review installation, database and update status. Save generated credentials before leaving setup.", "wordpress"})
	case "git", "laravel":
		repo, connected := gitForSite(data.SubscriptionServices.Git, item.ID)
		managed := v.DeploymentGuide == "laravel" || p.ManagedPHPVersion != "" || repo.DeploymentMode == "disabled"
		switch {
		case !found:
			steps = append(steps, launchStep{"Deployment access", "unknown", "The website policy could not be loaded. Check progress again before deploying.", "git"})
		case !perm.Git:
			steps = append(steps, launchStep{"Deployment access", "blocked", "Git is disabled for this website. Review the subscription plan and website permissions.", "git"})
		case managed && !perm.ManagedPHPDeployments:
			steps = append(steps, launchStep{"Deployment access", "blocked", "Managed PHP deployment is disabled for this website. Review the subscription plan and website permissions.", "applications"})
		default:
			source := launchStep{"Connect repository", "pending", "Connect Git and pull a reviewed commit.", "git"}
			if managed {
				source.Detail = "Choose No deployment and pull a reviewed commit. PHP applications will publish it."
			}
			switch {
			case repo.LastError != "" || repo.ConvergenceStatus == "failed":
				source.State = "failed"
				source.Detail = "Check repository access, branch and deploy key before pulling again."
			case connected && managed && repo.DeploymentMode != "disabled":
				source.State = "blocked"
				source.Detail = "Change Git to No deployment to keep source files outside the public directory."
			case connected && repo.FetchedRevision != "":
				source.State = "ready"
				source.Detail = "Pulled branch " + repo.Branch + ". Review the commit before deploying."
			}
			steps = append(steps, source)
			if managed {
				config := launchStep{"Configure application", "pending", "Select the repository, runtime, public path and health URL. Set required environment variables.", "applications"}
				if v.DeploymentGuide == "laravel" {
					config.Detail = "Use Laravel, public and /up. Configure Composer, database and APP_KEY in PHP applications."
				}
				if p.ManagedPHPVersion != "" && (v.DeploymentGuide != "laravel" || p.ManagedProfile == "laravel") {
					config.State = "ready"
					config.Detail = p.ManagedProfile + " · PHP " + p.ManagedPHPVersion + ". Review environment variables before deployment."
				}
				if source.State != "ready" {
					config.State = "waiting"
				}
				steps = append(steps, config)
				deploy := launchStep{"Deploy and verify", displayFallback(p.ReleaseStatus, "pending"), "Review the release and its health check before activation.", "applications"}
				if config.State != "ready" {
					deploy.State = "waiting"
				}
				if p.ReleaseStatus == "failed" {
					deploy.Detail = "Review the failed candidate in Releases. Check the active release before retrying."
				}
				if p.ActiveReleaseID > 0 {
					deploy.Detail += " Active release #" + formatJobID(p.ActiveReleaseID) + "."
				}
				steps = append(steps, deploy)
			} else {
				state := "pending"
				if source.State != "ready" {
					state = "blocked"
				} else if repo.DeployedRevision == repo.FetchedRevision {
					state = "ready"
				}
				steps = append(steps, launchStep{"Publish files", state, "Check the destination, then deploy the reviewed commit in Git.", "git"})
			}
		}
	}
	if perm.Valkey {
		state := "optional"
		if cache, ok := valkeyForSubscription(data.SubscriptionServices.Valkey, item.SubscriptionID); ok {
			state = valkeyStateWord(cache)
		}
		if !data.Capabilities.ValkeyAvailable {
			state = "unavailable"
		}
		steps = append(steps, launchStep{"Native Valkey", state, "Review the shared subscription cache and socket before enabling it in your application.", "redis"})
	}
	review := reviewCertificate(item, time.Now())
	state := "review"
	switch review.Tone {
	case "ok":
		state = "ready"
	case "run":
		state = "pending"
	case "fail":
		state = "blocked"
	}
	steps = append(steps, launchStep{"SSL/TLS", state, review.Label + ". " + review.Guidance, "ssl"})
	return steps
}

func newestSiteBackup(items []dashboard.Backup, siteID int64) (dashboard.Backup, bool) {
	var best dashboard.Backup
	for _, b := range items {
		if b.SiteID == siteID && (b.CreatedAt.After(best.CreatedAt) || b.CreatedAt.Equal(best.CreatedAt) && b.ID > best.ID) {
			best = b
		}
	}
	return best, best.ID > 0
}
