# Visual and interaction review of Nakpanel's screens

How to read the sources (there are no web sources; everything is local):
- `output/...` is an image or text file in the repo. "Live" means the image was captured from the real panel; its capture date is given.
- "Domain / Mail / Operations / Services fixture" are the opt-in preview tests `internal/control/web/{domain,mail,operations,services}_browser_test.go`, which render production templates with sample data on loopback. The path, viewport and theme follow.
- "Review fixture" is a throwaway preview kept outside the repo (Go `-overlay`), rendering the same production `RoutedDashboardPage` and `LoginPage` with sample customers, plans and long domain names, for screens the repo fixtures do not serve.
- Full-page captures displace sticky items (a sidebar or top bar floating mid-page, a visible "Skip to main content" button). Those are capture artefacts and are not reported as flaws.

## Screen-by-screen critique

### Takeaway
The design system is consistent at the level of colour, type and shell, but several screens ship with broken or unfinished layout inside that shell. The worst are dialogs that open in the top-left corner of the screen, a rejected sign-in code shown in success green, and Server backups on desktop, where text collapses to one letter per line.

### Cited Findings

#### 1. Tools & Settings > Server backups & recovery (admin)
- HIGH. Below "Recent archives" the "Website backup rotation" card collapses: its heading, "On" pill and paragraph wrap to one character per line and overlap other text. Sources: live `output/flow-audit/rotation/live-rotation-1440-light.png` (22 Dec); reproduced in the Domain fixture `/tools-settings/backups`, 1440x900 light, where the heading measured 47px wide by 339px tall and the whole page 7,727px tall.
- Cause: `.np-recovery-section` is a two-column grid (`1fr auto`, `assets/input.css:8476`) meant for a heading plus one button, while the rotation and incremental sections (`settings_data.templ:57` onward) put paragraphs, links and forms in it as direct children. Only tables and the open storage form span both columns (`input.css:8478`), so the `1fr` column shrank to 0px (computed `0px 1126px`).
- Change: make these sections block layout, or add a rule that everything except the heading and its button spans `1/-1`. At 390 the single-column rule applies and the text is readable (`output/flow-audit/rotation/live-rotation-390-light.png`).
- MEDIUM. The same page has uneven insets: the "Destinations" description runs into the card's right edge at 1440 (Domain fixture), and at 390 paragraphs and buttons sit flush against the card border while headings are indented about 30px (`live-rotation-390-light.png`).

#### 2. Service-plan editor (admin, reseller)
- HIGH. At 390 the six section tabs are drawn on top of each other and cannot be read ("verviewResour Services Customer PermDefaultsAdvanced"). Source: live `output/unified/live-service-plans-new-tab=services-390.png` (22 Dec). Change: use the same horizontally scrolling tab strip as other screens, or a select below 760px.
- MEDIUM. The Services section is 26 equally weighted checkboxes in ruled rows with explanatory notes placed after each group (`output/unified/live-1440-edit.png`, 20 Dec). Dependencies ("need server activation, web hosting, CPU, at least 64 MB") are prose, not enforced or shown next to the option.
- MEDIUM. Resources repeats an "Unlimited" checkbox and a "Hard Limit" or "Provisioning Default" tag on every field; the tags are louder than the values (`output/flow-audit/rotation/live-plan-1440-light.png`, 22 Dec). The rotation help text runs straight into the next heading "Enforced account resources" with no gap.
- LOW. The revision "active" pill breaks its dot and word onto two lines (same image).
- Works: the save bar stays pinned to the bottom with one clear primary button ("Update & Sync") and says what will not change.

#### 3. Service-plan list (admin)
- MEDIUM. At 1440 "Not set" and "In sync" wrap onto two lines in every row, and the two-line "In sync" pill becomes a grey lozenge (`output/unified/live-1440-plans.png`, 20 Dec). Price says "Not set" for every plan.
- MEDIUM. The only visible row action is a red "Delete" button, so the most destructive action is the most prominent one; its icon touches the label. Change: open the plan from its name and put Delete in a row menu.
- MEDIUM. At 390 the first plan starts about 740px down, after three stacked buttons, tabs, search, two selects, a Filter button and the bulk bar (`output/unified/live-390-plans.png`).

#### 4. Tools & Settings > Hosting controls (admin)
- MEDIUM. The comparison is hard to compare: each plan is a row about 246px tall listing the same 19 controls, so barely two and a half plans fit at 1440x895 and nothing lines up plan against plan (`output/unified/live-1440-compare.png`, 20 Dec). Change: controls as rows, plans as columns, with only differences highlighted.
- MEDIUM. Five equal outline buttons ("Add website", "Runtime readiness", "Service plans", "Add-on plans", "Reseller plans") share the filter row; at 390 the row is clipped at the card edge (`live-390-compare.png`, `live-320-compare.png`).

#### 5. Home, by role
- HIGH for customers. Two filled primary buttons compete: "View websites" in the header and "Add website" directly below (live `output/hosted-2026-12-18/ux-flow/after-5-1440.png`, 18 Dec; Review fixture `/dashboard` for all four roles). The template renders both (`workspace.templ`, `routedDashboard`).
- MEDIUM. Quick actions mostly repeat the sidebar (Backups, Activity, Tools & Settings).
- MEDIUM. "Capacity pressure" stretches to match "Recent websites", leaving a mostly blank white card for customers (Review fixture `/dashboard?role=client`, 1440x900 light) and for admins with few alerts (live image above).
- MEDIUM. Each recent website carries three pills, a repeated "PHP 8.4" text line, a last-check line and six small chips, about 113px a row. The PHP version appears three times.
- MEDIUM. A customer's Home shows the admin subtitle about server health although no server data is shown (Review fixture, client).
- LOW. Support View shows two banners, each with an "Exit support view" button, at once (Review fixture `/dashboard?role=support`). Strong safety signal, but it spends about 60px twice.

#### 6. Websites list
- MEDIUM. Every card repeats six same-weight buttons (Open, Files, PHP, SSL, Mail, DNS) plus a chevron, so three sites show 18 buttons and the domain name is not the strongest element (Domain fixture `/sites`, 1440x900 light; same content in `output/flow-audit/_sites.txt`, 22 Dec).
- MEDIUM. At 390 those buttons form a 2 by 3 grid and a card is about 260px tall, so about one and a half sites fit on the first screen (`output/hosted-2026-12-18/ux-flow/after-0-390.png`, 18 Dec; `output/unified/browser/local-0-390.png`, 20 Dec).
- LOW. "Add domain service" floats mid-header, detached from "Add website" (Domain fixture `/sites`, 1440).
- LOW. The same place has four names on one screen: "Websites" (sidebar), "Websites & Domains" (top bar), "Hosting services > Domains" (trail), "Domains" (heading).
- Works: status, SSL and PHP pills are readable at a glance, and subdomains are indented under their parent.

#### 7. Domain workspace: header and tabs
- HIGH. The header, status strip and tabs take about 367px of a 900px screen before any tab content, on every tab (Domain fixture `/sites/1?tab=...`, 1440x900). At 390 the content starts about 590px down of 844 (`output/phase9-recheck/live-390-_sites_1_logs.png`, 19 Dec).
- MEDIUM. "Last successful website check" wraps under the first status only, making the strip about 30px taller and lopsided. Same on live (`output/phase9-recheck/live-1440-_sites_1_applications.png`).
- MEDIUM. "Open website" stays the filled primary button on every tab and competes with that tab's own primary ("Create database", "Add Record", "Issue with ACME", "Create email address", "Deploy Laravel").
- MEDIUM. Eleven of 19 tools sit behind "More"; opening one renames "More" to that tool, so its siblings disappear from view.
- MEDIUM. Sites in a delivery mode such as static HTML get a different tab strip with another order and style and no "More" (`hostingNavigation`, `domain_workspace.templ:493`; Domain fixture `/sites/9/files`).
- MEDIUM. The Overview is mostly a grid of links repeating the tabs directly above it (Domain fixture `/sites/1`).

#### 8. Domain > Files
- MEDIUM. Opening Files drops the domain header, status strip and "Switch domain" and replaces them with a "File Manager" page head and a "Back to website" button, so one tab behaves like a different page (`workspace.templ:1934`; Domain fixture `/sites/9/files`).
- Works: the toolbar has one primary action, selection-only actions are disabled until something is selected, and the folder tree and list are clear.

#### 9. Domain > SSL/TLS
- MEDIUM. The lower half is loose: "Coverage and wildcard certificates" sits outside the card's padding against its left border, the shield icon touches "Check served certificate", and five buttons of similar weight surround "Issue with ACME" even when the certificate is already valid (Domain fixture `/sites/1?tab=ssl`, 1440 light; `certificate_lifecycle.templ:46`).
- Works: the green banner answers "is it secure?" immediately.

#### 10. Domain > DNS
- MEDIUM. The records table starts at the bottom edge of a 900px screen, behind a "Public DNS" card and a five-cell internal state strip ("Applied / desired 1 / 1", "SOA serial") (Domain fixture `/sites/1?tab=dns`, 1440).
- LOW. The strip puts value above label, while the Databases and Backups strips put label above value; the "active" pill stretches across its cell; the icon touches "Check public DNS".

#### 11. Domain > Mail
- MEDIUM. Two full-width amber banners and a half-width white "Check mail delivery" box are stacked with no gaps, pushing the address list below the fold (Domain fixture `/sites/1?tab=mail`, 1440 light).
- LOW. The upload icon touches "Import mail".

#### 12. Domain > Databases
- Works best of the tabs: one card, one primary action, usage, then rows.
- LOW. Each row spends a second line on two outline buttons.

#### 13. Domain > FTP & SFTP access
- MEDIUM. The "SFTP keys are stored..." paragraph has no padding and touches the card border, and the "Protect directory" button stacks its icon above its label (Domain fixture `/sites/1/access`, 1440; bare paragraph at `workspace.templ:1001`).

#### 14. Add domain
- MEDIUM. Eleven choices of equal weight, then a form beside them. Unavailable types look identical to available ones until selected; only then does bold grey text say the plan lacks it and the button greys out (live `output/flow-audit/c/live-views/setup-1440.png`, 22 Dec).
- MEDIUM. Administrator links (Plan settings, Resource limits, Server components, Hosting controls) sit between the form fields and the submit button, inside stacked divider lines.
- MEDIUM. At 390 the page is 1,693px tall and at 320 1,816px; the domain field comes after all 11 choices (`output/flow-audit/c/add-390.png`, `add-320.png`).
- Works: two clear groups, a visible selected state, and a submit label that names the type.

#### 15. First-site setup (Add Subscription)
- MEDIUM. One long form: 1,500px at 1440, 2,546px at 390, 2,677px at 320 (`output/flow-audit/_subscriptions_new_customer_mode_new.png`, `output/flow-audit/c/first-390.png`, `first-320.png`).
- MEDIUM. On phones the summary follows the "Create subscription" button, so people see it after committing.
- MEDIUM. At 390 the customer radio buttons are drawn far larger than any other radio or checkbox, with uneven gaps, and the two options differ in width (`first-390.png`).
- Works: at 1440 the live summary beside the form is clear and useful.

#### 16. Backups
- Works: `/backups` is the cleanest table in the product: clear columns, status pills, consistent row actions, tidy empty state (Domain fixture `/backups` and `/backups?empty=1`, 1440).
- MEDIUM. The subscription "Backup Manager" shows the same data in a different design: other columns, icon-only download and delete, and an "Incremental backup schedules" button jammed into the card's top-left corner (live `output/flow-audit/rotation/live-manager-1440-light.png`, 22 Dec).

#### 17. Login
- MEDIUM. A small card with "nakpanel login", two fields and a button: no server name, no help for a forgotten password, no show-password control (Review fixture `/login`, 1440x900; `pages.templ:3`). The signed-in sidebar shows the hostname, but the login page, where it matters, does not.
- Works: calm, on brand, one obvious action.

#### 18. Account security, certificates, updates, components (admin)
- LOW. In Server components the "ready" pills stretch to wide bars (live `output/phase9-recheck/live-1440-_tools-settings_components.png`, 19 Dec); at 390 the Certificates pills stretch across the row (`live-390-_certificates.png`).
- LOW. "Start enrollment" is a full-width button about 900px wide, while other pages use compact buttons (`live-1440-_account_2fa.png`).
- LOW. Website migration at 390 puts the "1. Check compatibility" heading and the "Source panel" select on one line with mismatched baselines (`output/unified/live-tools-settings-migration-390.png`).

#### 19. Customers (admin, reseller)
- Works: compact table, six rows in about 345px at 1440, one primary "Add customer", long emails fit (Review fixture `/customers`; same columns in live text `output/flow-audit/_customers.txt`).
- MEDIUM. No search or filter, unlike Subscriptions, Service Plans and Websites. Change: add the same search field. At 390 six customers take 1,869px, so this matters most on phones and for providers with many customers.

#### 20. Subscriptions list (admin, reseller)
- MEDIUM. Rows are about 108px tall at 1440, so about five fit; each has four identity lines, three usage lines, two pills and a "Manage" button (Review fixture `/subscriptions`). At 390 one subscription is about 480px tall and six make a 2,869px page. Change: two lines per row, with usage as one compact "1/5 domains" figure that turns amber near its limit.
- MEDIUM. A subscription at 5 of 5 domains looks the same as one at 1 of 5 (Review fixture, same page).
- LOW. "Add subscription" sits inside the table card at the left with a card icon; other lists put the add action in the page head with a plus.

#### 21. Subscription detail (admin, reseller)
- MEDIUM. Two filled primaries, "Add website" and "Add Domain", about 100px apart, start the same job (Review fixture `/subscriptions/20`, 1440 and 390; live text `output/flow-audit/_subscriptions_3.txt`). Change: keep one.
- MEDIUM. Each site block is about 213px tall with seven text links, a "..." menu and "Manage", so about two and a half sites fit at 1440.
- LOW. "active TLS" reads backwards. Change: "TLS active".
- Works: the right-hand facts panel answers owner, plan and limits without a click.

#### 22. Tools & Settings directory (admin)
- Works: 38 tools in named groups with one-line descriptions and a filter field; the clearest index in the product, and it holds up at 390 (Review fixture `/tools-settings`, 1440 and 390).
- LOW. At 390 it is 3,487px tall. Change: collapse the groups on phones.

#### 23. Global Mail page (all roles)
- HIGH. The page opens every domain in full: with six domains it is 3,973px tall at 1440 and 5,393px at 390 (Review fixture `/mail`). Change: a list of domains with counts, each opening its own workspace.
- HIGH. The address search is broken: the magnifier sits on its own line above the field and the placeholder is cut to "Search email addresse" (Review fixture `/mail`, 1440). The rule that lays it out is scoped to `.np-domain-mail` (`static/mail.css:21`), which this page does not use.
- MEDIUM. Icons touch "Manage domain", "Mailbox" and "Alias"; the domain name row touches the status box below it.
- MEDIUM. For administrators, `/mail`, `/databases` and `/dns` highlight nothing in the sidebar, because none of them is listed there. Customers do have a "Mail" item (Review fixture, 1440).

#### 24. Global Databases and DNS pages (all roles)
- MEDIUM. Both look like an older design: the create form is permanently open under the table, the "Databases" heading touches the card's top-left corner, and DNS shows its status as plain text without a pill (Review fixture `/databases`, `/dns`, 1440). Databases rows have no actions. Both are still linked or posted to (`migration.templ:52`, `workspace.templ:2465`). Change: retire them in favour of the domain tabs, or rebuild them as proper lists.
- MEDIUM. At 390 each database becomes a five-line block about 200px tall with an empty "Last error" line and a pill stretched across the row (Review fixture `/databases`).

#### 25. Service-plan editor, Overview (admin, reseller)
- MEDIUM. A six-cell strip and a synchronisation card come before the tabs, so the first field starts about 495px down at 1440x900 (Review fixture `/service-plans/2?tab=overview`). "Has subscriptions" sits beside the buttons as loose text; it stands in for a missing Delete button without saying so.
- LOW. The price field is labelled "Reference price, cents". Change: take a normal currency amount.
- MEDIUM. If the sync status cannot be read, the raw script error is shown: "Unexpected token '<' ... is not valid JSON" (Review fixture). The missing endpoint is a fixture artefact; showing the raw message is not, because the script prints `error.message` directly (`static/plan-sync.js:180`).

#### 26. Activity: issues, tasks, notifications (all roles)
- Works: one page, four plain tabs, readable rows, relative times in the inbox (Operations fixture `/activity`, 1440 and 390).
- MEDIUM. Two filter designs in one page: Issues and Tasks use labelled fields with "Apply" and "Refresh"; Notifications uses All/Unread plus a search button.
- LOW. Issues shows full timestamps with seconds, Notifications shows "22 min ago".
- LOW. At 390 the first notification starts about 580px down of 844.

#### 27. Managed Services and PHP runtimes (admin)
- Works: the best inner pages. Summary counts, grouped rows, one status pill and one Actions menu per row; problem PHP versions get a red edge and a reason (Services fixture `/tools-settings/services`; Domain fixture `/tools-settings/php`, 1440).
- LOW. "STARTUP", "PID" and "MEMORY" are repeated on every service row. Change: one header row.

#### 28. Domain > Applications and Valkey cache
- MEDIUM. A second, boxed tab bar sits under the domain tabs, and the last row of four buttons is flush with the card's lower-left edge (Domain fixture `/sites/7?tab=applications`, 1440).
- LOW. "Flush cache", a destructive action with typed confirmation, is always open at the foot of the card. Change: put it in a dialog.

#### 29. Dialogs (all roles)
- HIGH. Most dialogs open jammed into the top-left corner instead of the centre: Add DNS record, Create email address, Protect directory, Install custom certificate, all eight File Manager dialogs and the Activity details dialog measured at position 0,0 at 1440x900 (Domain fixture `/sites/1?tab=dns`, `?tab=mail`, `/sites/1/access`, `/sites/9/files`; Mail fixture; Operations fixture `/activity`). At 390 they are glued to the top edge.
- Cause, confirmed in code: the compiled CSS resets every element to `margin:0`, which removes the browser's own dialog centring, and the base `.np-dialog` rule (`assets/input.css:3361`) never puts it back. Only a few variants set `margin:auto` (confirmation, site removal, add subdomain, backup, command palette), and those are centred. Change: add `margin:auto` to `.np-dialog`. Drawers set their own position and need a check afterwards.

#### 30. Two-factor sign-in (all roles)
- HIGH. A rejected code is shown in a green success box (Review fixture `/login/2fa?error=...`, 390 dark and 1440 light; computed text colour `rgb(21,128,61)`). The template uses plain `np-notice` (`pages.templ:63`), whose default colours are the success ones (`input.css:4209`). The same plain class carries failure messages in `account_security.templ:14,64`, `hosting_controls.templ:33` and `workspace.templ:2110`; one settings wrapper overrides it to red (`input.css:3486`). Change: make the default neutral and use `np-notice-fail` here.
- MEDIUM. The recovery-code link and "Back to login" are packed tight against the Verify button.
- MEDIUM. A wrong password on the main login does not return to the form: the login template has no error slot (`pages.templ:3`), so people get a separate "Sign-in failed" page (`internal/control/http/error_ui.go:272`). Read from code, not seen rendered.

#### 31. Command palette (all roles)
- Works: Cmd+K opens it with focus in the field, quick actions first, arrow keys and Escape work, key hints at the foot (Review fixture `/sites`, 1440).
- LOW. Focus is drawn twice: a ring round the input and a double line round the header. Descriptions are cut ("Server administration and s...") while the space beside the name is empty.
- LOW. "backup" matched no quick action, so with the search service absent the palette showed only an error. The missing service is a fixture artefact.

#### 32. Notifications panel and Tasks menu (all roles)
- Works: the panel is compact, marks unread clearly, and shows source and relative time (Operations fixture, 1440).
- LOW. The Tasks menu beside it is a plainer design: full timestamps, no icons, no empty space around "All tasks".

### Inferences
- Many defects share one cause: content placed as a direct child of a card or grid without the padding or column rule its neighbours have. A lint or visual check on "card child without inset" would catch several at once.

### Gaps
- Some Domain fixture tabs (PHP, Hosting, WordPress, Statistics, Staging) show "policy is unavailable" or nothing because the sample data lacks a policy. That is a fixture artefact and is not reported as a flaw.

## Visual hierarchy: is the primary action obvious?

### Takeaway
List and create pages usually have one clear primary action. Home and the domain workspace do not.

### Cited Findings
- Two filled primary buttons on Home for every role: live `output/hosted-2026-12-18/ux-flow/after-5-1440.png`; Review fixture `/dashboard`.
- "Open website" competes with the tab's own primary on the Databases, DNS, SSL/TLS, Mail and Applications tabs: Domain fixture, 1440x900 light.

### Inferences
- Demoting "Open website" and "View websites" to secondary buttons would fix most of this without a redesign.

### Gaps
- Not tested with users; judgements are from inspection.

## Density and scanning: are lists easy to read?

### Takeaway
Backups, Customers and Managed Services scan well. Subscriptions, Websites, the subscription detail page and global Mail are too tall, because every row carries its full set of details and actions.

### Cited Findings
- Row heights at 1440: Customers about 58px, Websites about 90px, Subscriptions 108 to 124px, a site block in subscription detail about 213px, a plan in Hosting controls about 246px (Review fixture; `output/unified/live-1440-compare.png`).
- Repeated values that carry no news fill the rows: "PHP 8.4", "compliant", "Price: Not set", and "Last successful website check" with seconds and UTC on every site (Review fixture `/sites`, `/subscriptions`; `output/unified/live-1440-plans.png`).
- Long domains wrap onto a second line instead of being cut, so nothing is lost (Review fixture `/sites`, 1440). At 390 a long name takes four lines on `/sites/4`.
- DNS values wrap in full; one DKIM record takes five lines, and its host breaks mid-word ("default / ._domai / nkey") (Review fixture `/sites/1?tab=dns`, 1440).
- The Websites page has a Cards/Table switch; cards are the default.

### Inferences
- Showing only exceptions (failed, near a limit, out of date) would cut row height and make problems stand out. This affects administrators and resellers most.

### Gaps
- The Websites table view was not measured.

## Consistency between screens

### Takeaway
Colour, type and the sidebar are consistent. Page heads, tab strips, stat strips and icon-to-label spacing are not.

### Cited Findings
- The top bar search moves sideways with the length of the page title: its left edge was at about 328px on Home and 427px on Websites at 1440 (Review and Domain fixtures).
- "Tasks" and its badge touch ("Tasks0"), and zero is shown in the same filled purple as a real count. Live: `output/unified/live-tools-settings-extensions-1440.png` (22 Dec). Other live captures show no zero badge, so it seems to appear only until the first status update.
- The administrator avatar always reads "RA" whatever the account (`helpers.go:2634`; live images show "RA" beside "admin").
- Status words mix cases on one screen: "active" beside "Needs attention" and "Secured" (Domain fixture `/sites`).
- Icons touch labels on "Check public DNS", "Check served certificate", "Import mail", "Incremental backup schedules" and the plan list's "Delete".

- Page heads come in at least four forms: a kicker with a title, a breadcrumb with a title, a back button with a trail, and a title inside a card (Customers, Websites, Managed Services, subscription detail; Review and Services fixtures).
- Tab strips come in five looks: underline on the page (domain), white bar (Activity), grey filled bar (plan editor), boxed (Applications) and inside a card (subscription detail).
- Tab headings differ in size: Git 24px, Mail 20px, DNS, SSL/TLS, Backups and Logs 16px, Databases 15px (measured in the Domain fixture). The design guide sets h2 at 16px.
- Home's stat numbers are in a monospace face, unlike the same kind of card on Mail (Review fixture `/dashboard`, `/mail`; computed font `SFMono-Regular`).
- Dates appear as "24 Dec 2026 01:29:20 UTC", "12/23/2026, 8:30:41 PM", "22 min ago" and "Checked 8:31 PM" on different screens (Review, Operations and Services fixtures).
- Home says "Needs attention 0" above four listed items, while the sidebar says "3 critical". The badge counts open issues only; the list also adds certificate and capacity problems (`workspace.templ:615`, `helpers.go:3195`; Review fixture `/dashboard`).

### Inferences
- Icons touch their labels both with and without a `<span>` round the text (`mail_workspace.templ:115`, `workspace.templ:2114`), so the gap is missing from the shared button style. One rule there should fix them all.

### Gaps
- The exact cause of the icon spacing was not traced in the CSS.

## Mobile at 390 and 320

### Takeaway
Nothing scrolls sideways, and the menu works well, but pages are very long, the top bar is heavy and most controls are smaller than the design guide's own 44px.

### Cited Findings
- Page heights at 390 (Review fixture, sample data): Mail 5,393px, plan Resources 4,507, Home (admin) 3,771, domain DNS 3,502, Tools & Settings 3,487, Subscriptions (6) 2,869, Websites (8) 2,748, subscription detail 2,642, Home (customer) 1,636.
- No page scrolled sideways at 390 or 320 on the 29 routes measured.
- HIGH for phone users. Many controls stay 36px tall at 390: 33 of 43 on Mail, 34 of 56 on subscription detail. On Home the Files, PHP and SSL chips are about 40 by 24px. Change: apply the 44px rule to all buttons, selects and inputs below 760px.
- MEDIUM. The sticky top bar is 113px tall, 13% of an 844px screen, and has a keyboard shortcut hint that phones cannot use.
- MEDIUM. The bar's title is cut to "Subscript..." at 390 and to a single letter ("W", "M") at 320, while the page heading repeats it just below. Customers at 320 also get a search box cut to "Search" beside a subscription picker (Review fixture `/mail?role=client`, `/sites/1`). Change: drop the title or the second row on phones.
- HIGH. The plan editor's section tabs overlap at 390. Reproduced in the Review fixture (`/service-plans/2?tab=services`) as well as the live image in screen 2.
- MEDIUM. The task pop-up covers about 135px at the bottom at 390 (live `output/phase9-recheck/live-390-_sites_1?tab=ssl.png`, `live-390-_tools-settings_updates.png`, 19 Dec).
- LOW. In the phone "Domain tools" sheet the close button sits about 70px in from the right edge, and focus starts on "Back to website" at the bottom.
- Works: the slide-in menu, its focus handling and Escape; filters tucked behind one button on Websites; grouped domain tools.

### Inferences
- Most of the length comes from tables turned into label-and-value stacks. Two-line rows would roughly halve Subscriptions, Databases and DNS.

### Gaps
- Tested in an emulated viewport, not on a real phone.

## Dark theme

### Takeaway
Dark theme is in good shape. Status colours, borders and the primary button all hold up.

### Cited Findings
- Home, Websites, domain Mail, plan Services, Add Subscription, Databases and both login pages were checked at 1440 or 390; no text disappeared (Review and Domain fixtures, dark).
- LOW. Unticked checkboxes and radio buttons keep an unthemed grey-olive fill (Review fixture `/service-plans/2?tab=services`; live `output/unified/live-390-edit.png`, 20 Dec). Change: theme the unticked state.
- LOW. The login page background is dark in both themes, so the light theme's login card is the only light area (Review fixture `/login/2fa`, light).

### Inferences
- Cards and page background are close in tone, so hierarchy depends on thin borders; heavier pages look flatter than in light.

### Gaps
- Contrast ratios were not measured; that belongs to the accessibility work.

## States: loading, empty, error, success

### Takeaway
Empty and offline states are mostly good. Error colours and error placement are the weak point.

### Cited Findings
- Works: Websites, Customers and Backups have an icon, one sentence and one action when empty (Review fixture `?empty=1`).
- Works: when the connection drops, Activity keeps the list and says "Connection interrupted. Showing the last known updates." (Operations fixture, offline mode).
- Works: a rejected mailbox reopens its dialog with the message inside and the address kept (Mail fixture, `fixture_validation_error=1`). The password is cleared without saying so.
- HIGH. Rejected two-factor codes look like success (screen 30).
- MEDIUM. Staging's "Operation history" shows bare column headings when empty; the template has no empty case (`workspace.templ:1617`; Domain fixture `/sites/1/staging`).
- MEDIUM. A new customer's Home has two near-empty cards, four zeros and three filled buttons ("View websites", "Add website", "Choose a subscription"), with no clear first step (Review fixture `/dashboard?role=client&empty=1`). Change: show one "Add your first website" panel instead.
- LOW. Top-of-page error banners have no close button and no link to what failed (Review fixture `/sites?notice=...&kind=error`).

### Inferences
- The success-green default means any new message written without a variant will look like good news.

### Gaps
- Button behaviour while a form is submitting, and long-running progress, were not observed. The slow mode loaded before it could be captured.

## Interaction: keyboard, dialogs, tabs, validation

### Takeaway
Keyboard handling is better than the visuals suggest; dialog position is the main fault.

### Cited Findings
- Works: a skip link is the first Tab stop; dialogs move focus in and return it to the button that opened them; Escape closes the menu, palette, panel and dialogs (Review, Mail and Operations fixtures).
- MEDIUM. Websites has 91 keyboard stops for eight sites, 73 of them in the content (Review fixture `/sites`, 1440). Change: one link and one menu per row.
- LOW. The focus ring on sidebar items is cut off at the left and right edges (Review fixture `/sites`, 1440).
- LOW. Missing required fields show the browser's own bubble, which looks unlike the panel's messages (Mail fixture, Create email address). Change: show the message under the field.

### Inferences
- The groundwork for good keyboard use exists; cutting repeated row buttons would help keyboard and mouse users alike.

### Gaps
- No screen reader was used. The plan deletion dialog was not opened.

## First impression: is it credible beside modern hosting dashboards?

### Takeaway
Yes at a glance: the shell, palette, type and dark theme look current. Small layout faults on inner pages undo that quickly.

### Cited Findings
- What helps: calm sidebar, one accent colour, consistent pills, good PHP, Managed Services, Backups and Tools & Settings pages (Services, Domain and Review fixtures).
- What holds it back: dialogs in the corner, "Tasks0", icons touching labels, text flush against card edges, stretched pills, zero counts in full purple, lower-case raw states ("active", "compliant", "not validated"), a permanent "RA" avatar, and older-looking Databases and DNS pages (screens 1 to 30).

### Inferences
- Most of these are shared-style fixes, so perceived quality could rise sharply with little work and no redesign.

### Gaps
- No competitor screens were compared here; this is a judgement from inspection.

## Cross-screen patterns

### Takeaway
Six repeated habits explain most findings.

### Cited Findings
- Shared parts lack safe defaults: dialogs without centring, notices that default to success, buttons without an icon gap, cards without inset for direct children (screens 1, 9, 11, 13, 23, 29, 30).
- Everything is shown at once: every row carries all its actions and details (screens 6, 20, 21, 23).
- Two primary buttons compete (screens 5, 7, 21).
- Context comes before content: 367px of header on domain pages, 495px before the first plan field, 580px before the first notification on a phone (screens 7, 25, 26).
- The same job exists in two designs: Backups and Backup Manager, domain Mail and global Mail, domain DNS and global DNS, notifications and tasks (screens 11, 16, 23, 24, 32).
- Internal state is shown to everyone: "Applied / desired 1 / 1", SOA serial, "compliant", revision numbers (screens 2, 10, 20).

### Inferences
- Suggested order: fix the shared defaults first, then the plan tabs and phone tap sizes, then row density, then merge the duplicate pages.

### Gaps
- Effort was not estimated.
