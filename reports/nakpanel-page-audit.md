# Nakpanel page and interaction audit

Reviewed on local main based on `9151776`. The review used a disposable Ubuntu 26.04 Multipass clone, Chrome and isolated browser fixtures. No hosted changes were made.

## Coverage

The dashboard router in `internal/control/web/workspace.templ` has 34 page types. We exercised 27 in Multipass and rendered the remaining seven with fixture data. The matrix covered 128 distinct requested URLs, including tabs, support views and intentional redirects. Each was checked at 320 dark, 390 light and dark, 768 light, 1024 dark and 1440 light and dark. That gives 896 layout checks. These are viewport and theme checks, not 896 independent business transactions.

| Area | Pages and states checked | Changes or result |
| --- | --- | --- |
| Navigation and Home | Sidebar, search, mobile menu, task preview, inbox, long site names | Kept keyboard focus inside the mobile menu and made space for search and notification counts. |
| Sign-in and account | Login, authenticator challenge, recovery challenge, account security, sessions, missing pages | Kept the failed recovery form open, matched password toggle labels and added confirmation for disabling two-factor authentication or replacing codes. |
| Activity | Issues, tasks, history, inbox, preferences, notification details, navigation with unsaved changes | Failed tasks without a recorded cause show troubleshooting help. They no longer appear to be waiting to start. |
| Customers and resellers | Lists, details, account creation, provider selection, support view, reseller plans and My resources | Corrected login field handling, password clearing, provider choices and actions available in support view. |
| Subscriptions | New and existing customer onboarding, websites, resources, access, cache, mail, tasks, backups, activity and deletion | Status updates preserve custom settings. Plan changes use a separate action. Corrected account resets, credential return paths and actions during deletion. |
| Service plans | Hosting, add-on and reseller lists, create, edit, clone, WordPress preset, preview, bulk controls | Edits invalidate stale previews. Clone links preserve the source. Readiness and retention links move focus to the relevant section. |
| Websites | List, new site, setup, overview, hosting, PHP, DNS, SSL/TLS, mail and imports, databases, backups, files, logs, access, tasks, statistics, applications, Git, staging, cache, API, removal and progress | Fixed mobile controls, staging choices, confirmations, unchecked settings and log downloads. File actions and the editor toolbar remain reachable on small screens. |
| Application setup | PHP, static HTML, Git, WordPress, Laravel, Node.js, Python, alias, forwarding, DNS only and mail only | Reviewed the creation screens and plan-dependent controls. |
| WordPress Toolkit | Overview, plugins, themes, security, updates and activity | Checked selected tabs, scoped links and responsive layouts across administrator, client, reseller and support views. |
| Shared hosting tools | Mail, certificates, databases, backup list, archive file browser and removal review | Corrected mail guidance according to role and subscription status. Checked mail rules, DNS checks and certificate results with fixtures. |
| Tools & Settings | Directory, readiness, overview, services, components, updates, logs, operations, DNS, PHP, web statistics, hosting controls, security, mail server, queue, databases, backups, capacity, currency, migration and extensions | Explicit refresh requests live inventory. Cached results no longer cause repeated reads. Improved authorization, database feedback, backup controls and update status. |

## Verification

- All 128 requested URLs reached an HTTP 200 page. The final layout checks reported no page overflow, missing references, duplicate IDs or browser errors. A separate check of two missing paths returned the expected 404 screen on desktop and mobile.
- Automated axe checks for WCAG 2.0 and 2.1 A and AA rules reported no violations on the 128 sampled page states. This does not establish full accessibility conformance.
- The seven fixture-only dashboard types were reseller detail, reseller plan detail, add-on detail, My resources, full-page file editor, backup removal review and website removal progress. These used the production templates and assets. Role fixtures check rendering, not server authorization.
- All 17 Activity UX scenarios passed, along with the Activity navigation and polling suites. File actions passed in desktop, short desktop and touch layouts. The mail rules, DNS and certificate fixture passed at four widths in both themes.
- The generated assets, full Go suite (56 packages with tests), Go vet, 410 JavaScript unit tests and Git whitespace check passed.

## Boundaries

The browser review used available data and selected expanded dialogs. Disabled features such as scheduled tasks were exercised on enabled fixtures. Protected operations used intercepted responses or cancellation. The review did not restart a hosted server, send external mail, remove customer data, perform a live restore or provision every application. It does not certify production readiness or every possible user and permission combination.

## Follow-up review of inner pages

The first pass established page coverage and sampled interactions. For this follow-up, three agents reviewed applications, mail and hosting plans in parallel. The lead reviewed databases, backups, DNS, service controls and shared dialogs, then ran the combined tests. We used Chrome with local Nakpanel templates, scripts and controlled responses. The earlier Multipass results describe the first pass only.

### Research and application

| Reference | What we checked in Nakpanel | Findings and changes |
| --- | --- | --- |
| Plesk [subscription management](https://docs.plesk.com/en-US/obsidian/administrator-guide/customers-and-resellers/hosting-plans-and-subscriptions/managing-subscriptions.65125/) and [plan synchronization](https://docs.plesk.com/en-US/obsidian/reseller-guide/understanding-service-plans-and-subscriptions/syncing-subscriptions-and-plans.64611/) | Open a customer, prefill a subscription, handle incompatible plans, cancel a review, switch plans and inspect sync warnings. Edit reseller limits and preview. | Restored the reseller Save button. Kept draft choices after cancellation, opened the change-plan drawer directly and clarified when synchronization would replace custom settings. The invalid field and its tab stay visible on mobile. |
| Plesk [remote Git](https://docs.plesk.com/en/administrator-documentation/website-management/git-support/using-remote-git-hosting/) and [WordPress plugins](https://docs.plesk.com/en/wptoolkit/admin-guide-to-wp-toolkit/managing-plugins-for-wordpress/) | Open 11 website setup choices, seven PHP tabs, six WordPress tabs, installation and Git controls. Change the repository after verification, press Enter mid-setup and close sensitive dialogs. | Fixed premature submission, missed validation, stale Git verification and missing mobile labels. Dismissing WordPress dialogs clears passwords and resets uninstall choices. |
| Plesk [mail accounts](https://docs.plesk.com/en-US/obsidian/customer-guide/mail-settings/adding-mail-accounts.65700/), [aliases](https://docs.plesk.com/en-US/obsidian/customer-guide/mail-settings/creating-mail-aliases.65701/) and [automatic replies](https://docs.plesk.com/en-US/obsidian/customer-guide/mail-settings/setting-up-autoreply.65703/) | Edit forwarding after confirmation, generate a mailbox password, cancel an alias, change connection protocols, switch import sources and recover from failed checks. | Forwarding approval now applies to the current address. Fixed alias navigation, credential retention, mobile labels, access to the POP3 tab, and import validation and progress. |
| Plesk [database management](https://docs.plesk.com/en/customer-documentation/databases/managing-databases/) | Change connection examples, simulate unavailable storage, generate and reveal credentials, submit twice, edit a request and reopen during a delayed response. | Failed storage checks disable copying until a valid example is selected. An unchanged retry keeps its request key. Editing starts a distinct request. A late response leaves the new draft intact. |
| Plesk [backup restoration](https://docs.plesk.com/en/administrator-documentation/files/backups-and-restoration/restoring-backups/) | Browse files from inventory and subscription, search, clear, return, review a missing website and an exact replacement, dismiss restore and reopen. Simulate a refresh failure after acceptance. | Restored the correct return path. A new restore defaults to a safety copy. An accepted backup displays a visible progress message when the list cannot refresh. No restore was executed. |
| W3C [modal dialog guidance](https://www.w3.org/WAI/ARIA/apg/patterns/dialog-modal/) | Use Tab, Enter and Escape, verify focus return, then reopen dialogs. Check DNS type changes, private key uploads, directory passwords and service authentication. | Fixed stale DNS edits and restored the fields appropriate to the original record type. Shared dialog cleanup clears passwords and files. A canceled service action and a password retry triggered no implicit restart. A separately confirmed action was accepted once by the fixture. |

### Evidence and limits

- All 14 local browser acceptance scripts passed across the follow-up runs. They cover backup inventory, incremental backups, certificates and component maintenance, databases, DNS, files, site launch, mail rules, native applications, operations, PHP extensions, plan deletion, service controls and troubleshooting. The scripts are under `internal/control/web/*_browser_acceptance.cjs`.
- The checks used light and dark themes and widths from 320 to 1440 pixels. The device matrix varies by workflow. Additional mobile checks covered dialog bounds, Escape, keyboard focus return and automated accessibility rules. Mail checks covered 14 mobile states.
- Asset generation, the full Go suite, Go vet, all 417 JavaScript tests and the Git whitespace check passed. The three initially failing JavaScript fixtures were updated to supply the shared form validation helper and the dialog lookup used by the application.
- The follow-up used isolated fixtures for protected operations. It did not test real mail delivery, alter hosted DNS, restart real services, restore live data, apply packages, provision every application, or repeat the entire Multipass matrix on the changed build. No push or deployment was performed.

## Follow-up after the SSL screenshot

This pass started from `16e122a`. The earlier review missed a real spacing defect. The live provider certificate heading and timestamp were only one pixel from their card border. The website table touched that card. The earlier checks for overflow, accessible names and successful navigation could all pass with this layout.

### Findings and fixes

| Area | What changed |
| --- | --- |
| Website and service certificates | The searchable website list comes first. Suspended websites stay visible below active ones with their suspension reason. Mail and webmail each group the hostname, expiry and protocol checks. The issue dialog checks required fields and names the domain and issuer before confirmation. Reopening clears the selection. |
| Settings and Activity | The mobile Plan checks heading had collapsed to zero width. It now wraps normally. Updated checkboxes, preference navigation and System Updates status badges. |
| Website tools | Wrapped status and application navigation, adjusted staging, Git and PHP controls, and improved guidance for unavailable HTTPS and backup actions. |
| Customers, subscriptions and service plans | Removed duplicate create actions, repaired narrow limit fields and clarified mail and Valkey availability. Add-on details now use the reseller owner and add-on assignments. An unrelated hosting plan with the same numeric ID could previously supply incorrect subscription information. |
| Backups | Aligned the schedule action with the manager controls. The global picker pairs each eligible website with its subscription. Website, subscription and WordPress views use the same count and storage checks. Available recovery history remains accessible. |
| Databases and lists | Added database search, sorting and engine filters. Tablet layouts keep list controls and row actions within the workspace. |

### Verification and limits

- The production check was read-only and focused on the certificate page and the two suspended test sites. Neither site was deleted. No hosted changes were made.
- On a disposable Ubuntu 26.04 Multipass clone, Chrome visited 126 requested URLs at 320, 390, 768 and 1440 pixels. The final pass made 504 viewport checks, including intentional redirects. It found no page overflow, failed navigations or overlapping adjacent controls under the measured conditions.
- The scan also inspected 363 disclosure instances and 149 dialog samples across routes at mobile and desktop widths. These counts include repeated components. Measured flags on 12 routes involved overlays, menu positioning and fieldset legends. Separate checks opened row menus and modal dialogs, including the animated database drawer after its transition. Certificate paging and backup selection across two subscriptions were exercised on the VM without submitting either action.
- Three parallel reviews covered accounts and plans, website tools, and settings. Local browser fixtures covered keyboard interaction, light and dark themes, cancellation, error handling and restricted states. All 15 browser acceptance scripts passed. A mail preview server initially reported a broken pipe when Chrome canceled navigation. It now separates template rendering from response writes. The browser and preview tests both passed on rerun.
- Generation, the full Go suite, Go vet, 417 JavaScript tests and the Git whitespace check passed. These checks sample workflows. They do not establish complete live coverage of every permission, dataset or external service. No release was pushed or deployed during this follow-up.

## Live follow-up after the first deployment

The first signed deployment of `5c6f7aa` served 397 signed-in URLs across 30 routed page types. The inspection used seven desktop, tablet and phone combinations in light and dark themes. Live checks blocked form submissions. The inspection included administrator and customer support views. The reseller-only resource page and the temporary setup and removal progress screens still need role-specific or in-progress fixture data.

The live checks reproduced a hidden subdomain form footer, clipped File Manager actions at tablet width, crowded DNS record labels and unreadable add-on names on small phones. The plans list also showed zero disk and domain increases for a backup-only add-on. The follow-up patch shows the additive resources supplied by each plan. It leaves entitlement calculations unchanged.

Loopback Chrome regression tests checked the subdomain buttons by hit testing, exercised the file menu at 1024 pixels, measured DNS record metadata at 320 pixels and confirmed that an add-on supplying 16 backup slots shows that quantity. The tests also exercised keyboard cancellation, light and dark themes and plan deletion against fictional records. Generation, the Go suite, Go vet and all 417 JavaScript tests passed before the follow-up deployment.
