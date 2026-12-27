# Coordinator's checks on the key findings

Checked directly against the code at commit 7820388 (December 2026) and two live screenshots. Nothing here was tried on a running panel. Where this file and another notes file disagree, use this file. Paths are under `internal/control/` unless they start with `output/` or `deploy/`.

## Confirmed in code

| Finding | Evidence |
|---|---|
| "Apply add-ons" removes any add-on that is not ticked. The boxes never show what is already applied, there is no confirmation, and no code passes the current add-ons to the page. | `web/workspace.templ:3055-3065`, `quota/provider.go:1568-1580`, handler `http/server.go:3556-3585` |
| Admin and reseller `/mail` redirects to `/sites` when no mail domain is given. | `http/mail_workspace.go:30-45` |
| Database search results link to `/databases?focus=ID`; no Go, templ or JavaScript code reads `focus`. | `workspace/store.go:324` |
| "Hosting settings" opens `/web-server` from the domain drawer but `?tab=hosting` from the command palette. The "Hosting" tab opens `/web-server`. | `web/domain_workspace.templ:125`, `web/static/command-palette.js:5`, `web/workspace.templ:1644` |
| The audit list returns nothing for anyone except administrators, so the subscription Activity tab has no events for customers and resellers. | `workspace/store.go:377-379`, `web/workspace.templ:3122` |
| "Recent websites" shows the first six sites ordered by id, which are the oldest. | `store/sites.sql.go` (`ORDER BY id`), `web/attention.go` `recentSites` |
| The "Needs attention" badge counts only open issues, while the list below also shows other items. | `web/workspace.templ:615` |
| The sidebar health label falls back to "All services healthy". `sidebarAttention` never looks at `OperationsError`, so a failed status check can read as healthy. | `web/attention.go:304-313`, `web/helpers.go:3282-3308` |
| "Review hosting resources" leads customers to `/my-resources`, which is not in the customer route list. | `web/site_create.templ:37`, `http/server.go` `workspaceRouteAllowed` |
| The customer list has no search, filter, sort or paging. The only customer write routes are create, login, status, bulk status and provider transfer, so details cannot be edited. | `web/workspace.templ:2478-2497`, `http/server.go:416-419,491` |
| Reseller-plan search and filters have no effect: the table loops over every plan. | `web/workspace.templ:4018-4026`, `:4120` |
| Resetting a DNS zone without recent authentication returns a bare 428 error; the "Authorize protected changes" step is a separate menu item. | `http/dns_template.go:338-340`, `web/workspace.templ:2159` |
| Bulk suspend warns about "customers and their hosted websites"; single suspend mentions only panel access. Which is true was not traced. | `web/workspace.templ:2492`, `:2510` |
| Base `.np-dialog` has no margin rule, and the compiled reset sets `margin:0` on everything, which removes the browser's own centring. Only variants with `margin:auto` are centred. Position was measured in local fixtures, not on the live server. | `web/assets/input.css:3361`, compiled `web/static/app.css` |
| A rejected 2FA code is re-rendered in plain `np-notice`, whose default colours are the success colours. Four other failure messages use the same class. | `web/pages.templ:63`, `web/assets/input.css:4209-4220`, `web/account_security.templ:14,64`, `web/hosting_controls.templ:33`, `web/workspace.templ:2110`, handler `http/login_security.go:693-701` |
| A wrong password returns a separate 401 error page, not the login form. After too many 2FA attempts people are sent back to `/login` with no explanation. | `http/login_security.go:531-536`, `:678-686` |
| Assets have no compression, `ETag`, `Last-Modified` or `Cache-Control`. No proxy or middleware adds them: the panel listens on 7443 itself, and nothing under `deploy/` proxies it. | `web/assets.go`, searches of `http/`, `cmd/panel` and `deploy/` |
| File sizes, raw then gzip: app.css 300 KB, 48 KB; app.js 310 KB, 69 KB; operations.js 70 KB, 18 KB; navigation.js 68 KB, 16 KB. The font is 352 KB and gzip does not shrink it. | measured with `gzip -9` |
| The login page loads the full app.css and app.js. | `web/pages.templ:3-40` |
| Plan reference prices are hardcoded with a dollar sign. | `web/helpers.go:3325-3330` |

## Confirmed in live screenshots (22 December 2026)

- **Server backups, 1440px:** the "Website backup rotation" heading and text wrap to about one letter per line. `output/flow-audit/rotation/live-rotation-1440-light.png`. Cause: `.np-recovery-section` is a `1fr auto` grid (`web/assets/input.css:8476`) used for content it was not built for (`web/settings_data.templ:57`).
- **Plan editor, 390px, dark:** the six section tabs overlap and cannot be read. The unticked checkboxes are also grey rather than themed. `output/unified/live-service-plans-new-tab=services-390.png`.

## Conflicts resolved

- **Phone control size.** One track lists 44px targets as done; another measured 33 of 43 Mail controls under 40px. Both are right. The 44px rule is written component by component, so many controls miss it. Report it as partly done: replace the scattered rules with one shared rule.
- **WCAG and 44px.** WCAG 2.2 AA asks for 24px. 44px is Nakpanel's own design-guide rule. Only one control was found under 24px. Do not call the 36px controls a WCAG failure.

## Limits to state in the report

- Page timings are simulated on a local HTTP/1.1 server. The before and after gap is more reliable than the absolute seconds.
- No screen reader, real phone or real user was tested.
- Reddit, G2 and Capterra could not be read, so complaints come mainly from vendor forums, reviews and surveys.
- No vendor published measured results for a redesign, and no controlled study was found on command palettes, onboarding checklists, plan-limit messages or site-first navigation.
