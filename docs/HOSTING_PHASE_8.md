# Phase 8 hosting workflows

## 8.1 Server Components

Administrators can use search or Tools & Settings → Server Components to recheck native capabilities, PHP 8.3 through 8.5, the phpMyAdmin bridge and managed services. Cached service results are marked unknown. Use Inspect service to open the matching unit and its audited controls. Installation and bridge pairing remain root operations using the signed release. Follow [Native hosting](NATIVE_HOSTING.md) and [PHP maintenance](PHP_SECURITY_MAINTENANCE.md). Database actions check the bridge again at launch.

## 8.2 Deployment

Choose a PHP source on Add domain. To reopen the checklist, use Deployment guide on a website overview. Each guide is a shareable URL within the current account scope. Progress comes from observed service state. Switching guides never modifies the site. Check progress reloads the observations.

- Blank PHP and ZIP use File Manager. Only publish reviewed public files, remove uploaded archives and check the result in a browser. Archive publication is manual. Back up before overwriting files.
- Git can publish directly. Laravel uses Git with No deployment, then PHP applications. Pull a reviewed revision, choose Laravel, configure environment and health path, then deploy. Use Releases for activation status and eligible rollbacks. Keep application code and secrets outside the public directory.
- WordPress creation retains the single display of generated credentials. Follow the installation through the Toolkit, including partial installations.
- SSL retries preserve the site. Valkey settings affect the entire subscription.

## 8.3 Domain overview

Release and backup summaries cover the current site. A failed latest attempt can coexist with an active release. Open a site issue to review the same record as in Activity. Opening a guide, reviewing a backup or visiting a website does not acknowledge an issue.

## 8.4 Diagnostics

Expand Explain failure on failed tasks and open issues, or Explain log errors in website logs. Fixed rules run in the browser. Line numbers refer to the current filtered response. Guidance is a troubleshooting suggestion. No external inference, automatic repair or automatic retry runs. Confirm recovery separately. Backup retries still require administrator preflight and confirmation.

## Integrated workflows

Check again reads live runtime capabilities. A failed capability probe cannot mark an older result as ready. The service and database bridge checks report their own outcomes. Service links select the requested unit on initial load and leave focus alone on refresh.

The guide stays with the selected website through file actions, searches, Git settings and PHP application tabs. Close checklist ends it. A Laravel guide can suggest defaults for a new application. It leaves existing managed application profiles intact. Git and managed PHP deployments must both be enabled in the effective hosting policy for Laravel.

The overview selects the most recent backup for that website before applying the inventory limit. It distinguishes an unavailable inventory from an empty one. Use Backups to filter by website, check retained copies or review a restore before confirming.

## 8.9 Optional on-device troubleshooting

Open **Explain failure** on a failed task or an open issue, or **Explain log
errors** in a website’s logs. The standard checks are available without AI.

To request a second explanation, check **Allow on-device AI for this
explanation** and choose **Explain with AI**. If several log categories match,
choose one from the list first. Consent starts off and resets when the details
close, the logs refresh or the page changes.

Nakpanel checks the browser's [Prompt API](https://developer.chrome.com/docs/ai/prompt-api)
only after this request. It proceeds only when an English text model is already
available. There is no model download request, external provider, API key or
network fallback in Nakpanel. A browser without a ready model keeps showing the
standard checks. A ready model can work offline. Use **Cancel** to stop an
explanation, or wait up to 20 seconds for a result.

The prompt uses one fixed category from the diagnostic catalog. It excludes
raw logs, searches, addresses, task descriptions and credentials. The result
appears as plain text and cannot initiate a retry, repair or configuration
change. It can be wrong. Compare it with the standard checks before acting.

### Local checks

Run the two loopback fixtures in separate terminals, then export the displayed
URLs as `NP_DOMAIN_PREVIEW_URL` and `NP_OPERATIONS_PREVIEW_URL` for the browser
test. The test uses Playwright and a simulated local model. It does not require
a downloaded model or a real account.

```sh
NAKPANEL_DOMAIN_UI_PREVIEW=1 go test -run '^TestDomainWorkspaceBrowserPreview$' -v ./internal/control/web
NAKPANEL_OPERATIONS_UI_PREVIEW=1 NAKPANEL_OPERATIONS_UI_NAVIGATION=1 go test -run '^TestOperationsBrowserPreview$' -v ./internal/control/web
node internal/control/web/assistant_browser_acceptance.cjs
node --test internal/control/web/static/diagnostics.test.cjs
```

The local diagnostics catalog includes native applications, package changes
and webhook delivery. The assistant discards empty answers and common links,
command examples and credential requests. These checks cannot guarantee a
correct or safe answer. No generated text is used to construct control-panel
actions.
