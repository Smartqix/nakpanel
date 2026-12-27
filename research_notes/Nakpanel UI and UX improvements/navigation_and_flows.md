# Nakpanel: information architecture, navigation, task flows and wording

Source: repository code at commit 7820388 (22 Dec 2026). Nothing was run, built or opened in a browser. Click counts are derived from the templates, not measured.

Citation shorthand. All paths are under `internal/control/`.

| Short | File |
|---|---|
| W | `web/workspace.templ` |
| DW | `web/domain_workspace.templ` |
| DI | `web/domain_inventory.templ` |
| SC | `web/site_create.templ` |
| BM | `web/backup_manager.templ` |
| DB | `web/database_workspace.templ` |
| CL | `web/certificate_lifecycle.templ` |
| MW | `web/mail_workspace.templ` |
| MD | `web/mail_design.templ` |
| H | `web/helpers.go` |
| ATT | `web/attention.go` |
| SD | `web/settings_directory.go` |
| CP | `web/static/command-palette.js` |
| S | `http/server.go` |
| ERR | `http/error_ui.go` |
| ST | `workspace/store.go` |

Severity: **High** = wrong result, data loss, or a common task blocked or misdirected. **Medium** = repeated friction or misunderstanding. **Low** = polish.
"Confirmed" means both ends of the behaviour were read in code. "Inferred" is marked where it applies.

---

## 1. Page map, duplicated objects and click counts

### Takeaway
The shell is consistent, but the same tool is reachable from up to seven places under different names, and several global pages are dead ends that cannot do what the site-level page can. Core jobs take 1 to 4 clicks; restore (6 from site level), DNS and mailbox creation are the slow ones.

### Cited Findings

**Page map by role**
- **Administrator sidebar:** Home; Customers, Resellers, Websites, Subscriptions, Service Plans; Activity, Tools & Settings (W:240-253).
- **Reseller sidebar:** Home; Customers, Websites, Subscriptions, Service Plans; Activity, Tools & Utilities, My Resources (W:254-267).
- **Customer and Support View sidebar:** Home; Websites & Domains, Mail, Backups, Activity; Account & Usage, which opens `/subscriptions` (W:268-280). There is no Databases, DNS or SSL entry.
- **Top bar, all roles:** search box, command palette, theme, Tasks, Notifications; a subscription selector for customers and Support View only (W:323-351).
- **Global pages without a sidebar entry:** `/databases`, `/dns`, `/certificates`, and for admins `/backups` and `/mail` (S:535-539). The settings directory links certificates, mail and backups (SD:37, 44, 53).
- **Domain workspace:** 8 visible tabs plus 11 under "More", 19 destinations in all (W:1640-1672).
- **Subscription detail:** 8 tabs (W:2756-2769) plus a permanent properties rail (W:2838-2936).
- **Service-plan editor:** 6 tabs (W:4316).
- **Admin settings directory:** 6 groups, about 38 entries (SD:16-70).

**Problems**
- **High, admin and reseller: `/mail` never opens mail.** The handler redirects both roles to `/sites` when no mail domain is given (`http/mail_workspace.go`:35-45). Yet the settings directory offers "Domain mail: Manage mailboxes, aliases and forwarding" (SD:44), the reseller page offers "Mail Policy: N owned mailboxes" (W:478), and the migration guide says to open "Mail import" at `/mail` (`web/migration.templ`:52). All three land on the website list with no explanation. *Change:* give providers a real cross-customer mail list, or remove the three links and relabel them "Choose a website to manage mail".
- **High, all roles: a database search result leads to a page that cannot manage the database.** Search returns `/databases?focus=<id>` (ST:324). No code reads `focus`. The global page shows Name, User, Engine, Status and Last error with no row actions (DB:46-73), while phpMyAdmin, connection details, password reset and retry exist only at site level (DB:15-36). *Change:* link the result to the owning site's Databases tab with the row opened, and reuse `databaseRowActions` on the global page.
- **High, admin, reseller, customer: two different pages are both called "Hosting", and one label has two destinations.** The "Hosting" tab opens `/web-server`, the nginx controls (W:1644, W:1022-1069). The status strip "Hosting" opens `?tab=hosting`, which holds website status, document root and HTTPS redirect (DW:68, W:811-836). "Hosting settings" in the Domain tools drawer and overview goes to `/web-server` (DW:125, 258), but "Hosting settings" in the palette goes to `?tab=hosting` (CP:5, 184). No tab links to `?tab=hosting`. *Change:* merge into one Hosting page with Status and HTTPS first and nginx values under Advanced.
- **Medium, customer: no direct route to Databases, DNS or SSL** (W:268-280). They must go through a website each time. *Change:* add Databases to the customer sidebar; keep DNS and SSL per website but add DNS to the Home quick links, which offer Files, PHP, SSL, Databases and Mail but not DNS (W:732-739).
- **Medium, admin, reseller: global `/dns` is a dead end.** It lists zones as plain text with no link to the record editor, plus a raw "Configure DNS" form asking for an IPv4 address (W:2452-2476). No link to it was found in the templates; `web/operations_settings.go`:92 uses `/dns` for a server issue. *Change:* link each domain to its DNS tab, or retire the page.
- **Medium, all roles: the global database form gives a worse result than the site form.** It has no password field and one engine option, "mariadb" (DB:78-84). The server then generates a password (`provision/manager.go`:645-650), and no screen that shows it was found (inferred). The site form requires a password and warns that it cannot be viewed again (W:2394-2410, DB:9-13). *Change:* one creation form everywhere.
- **Medium, all roles: "Create backup" differs in three places.** Global asks the user to type the domain (BM:234), the subscription manager offers a list (BM:139-145), and the site page needs nothing (W:2442). *Change:* always select, never type.
- **Medium, customer: the subscription selector in the top bar always goes to Home** (W:343-346, `web/static/app.js`:4786). It loses the current page. On Home, websites, capacity and counts ignore the selection (W:505-663); only the operations query reads it (`http/operations.go`:564). *Change:* keep the current route and filter the page, or remove it from Home.
- **Medium, admin in Support View: links leave the customer scope.** "Subscription details" on Mail uses a raw `/subscriptions/ID` path (MW:73), not `workspacePath`. Capacity "Review" links in Support View point back to Home (H:2407-2414), although subscription detail exists there (S:923-928). *Change:* use `workspacePath` in both.
- **Medium, admin: settings entries that only jump to a chooser.** "Website applications" → `/sites`, "Scheduled tasks" and "Valkey cache" → `/subscriptions`, "Web server" → Managed services (SD:27, 29, 30, 69). "Service plans", "Resellers" and "Add website" repeat the sidebar and Home (SD:64, 67, 68). *Change:* keep settings for server-wide settings; let the palette handle the rest.
- **Medium, reseller: Tools & Utilities repeats the sidebar under misleading names.** "Plan Defaults" → Service Plans, "Mail Policy" → website list, "Backup Policy" → backup list, "Provider Capacity" → My Resources (W:464-499). *Change:* remove the page and move Account security to the account menu.
- **Low, all roles: "Switch domain" lists every website without search** (DW:22-42). *Change:* add a filter once there are more than about 10 sites.
- **Low, admin: `/reseller-plans` duplicates Service Plans → Reseller Plans** (W:4191-4200 against W:4106-4124).

**Clicks from Home (login = 0; form filling not counted)**

| Job | Clicks | Path |
|---|---|---|
| Add a website | 1 | Home "Add website" (W:513-515) |
| Create a mailbox, customer | 2 | Mail → "+ Mailbox" on the domain card |
| Create a mailbox, admin | 2 or 4 | Home site row "Mail" → "Create email address" (MW:118); otherwise Websites → domain → Mail → Create |
| Create a database | 2 or 4 | Home site row "Databases" (W:737) → Create; otherwise Websites → domain → Databases → Create |
| Edit DNS | 3 | Websites → card "DNS" (DI) → Add record |
| Issue SSL | 3 | Home site row "SSL" → "Issue with ACME" → confirm (CL:68-72) |
| Restore a backup, customer | 3 | Backups → Restore → confirm (BM:252-256) |
| Restore a backup, site level | 6 | Websites → domain → More → Backups → Restore → "Queue restore" (W:2435) |
| Open the file manager | 1 or 2 | Home site row "Files"; or Websites → Files |
| Change PHP version | 2 | Home site row "PHP" → select and save |
| Add customer with subscription | 1 | Home "Add subscription" → "New customer" in one form (W:518, W:3756-3910) |
| Find out why something failed | 1 | Home "Needs attention" row opens the detail (W:627) |

Mailbox creation needs one more step when mail is off for the domain (MW:141-145).

### Inferences
- The Home shortcuts only work for the six sites listed, so on a server with many sites the longer path is the normal one.
- Databases, backups and tasks appear at global, subscription and site level, and nothing tells the user which level to use. A rule such as "site level is where you act, global level is where you find" would settle it.

### Gaps
- Click counts were not checked in a running panel.
- Whether the generated database password is ever shown was checked by search only.

---

## 2. Domain workspace, subscription page and plan editor

### Takeaway
All three screens expose everything at once. The domain workspace offers 19 tools through up to seven overlapping menus with drifting names, and the subscription Resources tab contains a form that can silently remove add-ons.

### Cited Findings

**Domain workspace**
- **Medium, all roles: the same tools appear in up to seven places:** tabs, "More", the Domain tools dialog (DW:121-158), the status strip (DW:64-100), the Overview grid (DW:248-279), inventory card links and the expanded card grid (DI:104-126, DW:380-416), and Home quick links (W:732-739). *Change:* keep one tab bar with grouped "More", plus the palette. Turn Overview into status and next steps.
- **Medium, all roles: the same tool has different names.**

| Tool | Names in use |
|---|---|
| Web server | "Hosting" (W:1644), "Hosting settings" (DW:125), "Hosting & nginx" (CP:6, W:835) |
| Applications | "PHP applications" (W:1668, CP:17), "Applications" (DW:144, 268); it also hosts Node.js and Python |
| File access | "FTP & SFTP" (W:1657), "FTP / SFTP access" (DW:136), "Access" (H:918-919), "Account Access" (W:2763) |
| Mail | "Mail" (W), "Mail accounts" (DW:129) |
| Backups | "Backups" (W, DW:241), "Backups & restore" (DW:143, 271) |
| Certificates | "SSL" (DW:91), "SSL/TLS" (W), "SSL/TLS certificates" (DW), "TLS" |
| Statistics | "Statistics" (DW drawer), "Logs & statistics" (DW:277), which opens Statistics only |

  *Change:* one constant per tool, used by tabs, drawer, overview, palette and page heading.
- **Medium, all roles: the Overview grid leaves out Logs, Scheduled tasks and Staging** (DW:248-279). Logs are the usual first stop when a site breaks. *Change:* add Logs, and fix the "Logs & statistics" label.
- **Medium, all roles: scheduled tasks have two different forms.** The site form is inline with about 10 fields including type and timezone (W:1185-1204). The subscription form is a drawer without type or timezone (W:3453-3532). Both need raw cron (`0 2 * * *`) with no presets, and the site table has no empty state. *Change:* one drawer with presets such as hourly, daily and weekly, and only the field for the chosen type.

**Subscription detail**
- **High, admin and reseller: applying add-ons can silently remove existing ones.** The checkboxes never show what is applied (W:3061 has no `checked`). The server deletes every add-on on the subscription, then inserts only the ticked ones (`quota/provider.go`:1568-1580; handler S:3556-3584). Ticking one new add-on therefore removes the others, and the message says "Add-on plans updated." (S:4123). No template shows applied add-ons. *Change:* preselect current add-ons, show what will be added and removed, and confirm removals.
- **High, customer and reseller: the subscription Activity tab is always empty.** It reads audit events (W:3122, `web/subscription_detail.go`:248-260), but the audit query returns nothing for non-admins (ST:377-379). They see "Nothing from this subscription in the recent window". Admins see only events within the latest 50 server-wide (`dashboard/dashboard.go`:647). *Change:* query by subscription with role scope, or use the Operations history already available to those roles.
- **Medium, admin and reseller: "Change plan" takes four steps.** The header button only opens the Resources tab (W:2743), then "Change plan…" (W:3033), choose, submit, confirm (W:3045). "Synchronize now" appears twice (W:2747, 3011). *Change:* open the drawer from the header.
- **Medium, admin and reseller: the Resources tab stacks too much.** Mode, limits, plan, status, add-ons, a custom snapshot of about 27 inputs (W:3610-3671), and "Hosting policy overrides", which is open by default (W:3210). *Change:* default to limits and plan; collapse overrides and custom limits behind "Customise this subscription".

**Service-plan editor**
- **Medium, admin and reseller: about 115 settings across six tabs** (W:4306-4521; static count: Overview 5, Resources 24, Services 26, Customer Permissions 5, Defaults 33, Advanced 22). Related settings are split: Valkey is on three tabs, DNSSEC is in Defaults while wildcard TLS and request filtering are in Services (W:4416). *Change:* group by service, so each has "allowed", "limit" and "default" together, and offer two or three starter templates.
- **Low: small frictions.** "Reference price, cents" (W:4320), a "Web server" select with one option (W:4442), and a required "Revision reason" on every edit (W:4327). *Change:* use a currency field, drop the one-option select, make the reason optional.

### Inferences
- The unused templates `domainOverview` (W:887), `domainStatistics` (W:1206) and `subscriptionBackupsPanel` (W:3161) have no callers. They carry older labels and should be deleted under the repo's no-legacy policy.

### Gaps
- Setting counts are static and may differ where fields depend on server capabilities.
- The Valkey form, the PHP application page and the WordPress page were only partly read.

---

## 3. Home for each role, first run and empty states

### Takeaway
Home answers "what needs my attention" well for an administrator, but its counts and panels contradict each other, and it does not answer "what should I do next" on a fresh install or for a new customer.

### Cited Findings
- **High, admin: "Recent websites" shows the oldest websites.** The admin list is ordered by id ascending (`store/sites.sql.go`:156, `dashboard/dashboard.go`:575), Home takes the first six (ATT:422-428, W:654) and re-sorts them by name (W:696). For customers and resellers it is the first six alphabetically (ST:175). *Change:* order by creation or last activity, or rename the panel.
- **High, new customer and fresh install: no first-run guidance.** No checklist, welcome or getting-started flow was found; the only checklists are per-site deployment guides (`web/launch.templ`:26-52). With no websites, Home says "No websites yet… Choose a subscription" and links to `/subscriptions` (W:690-693), which on a new install is also empty. *Change:* admin checklist: create a plan, add a customer, set nameservers, configure mail, set a backup destination. Customer checklist: add a website, point DNS, turn on SSL, create a mailbox.
- **Medium, all roles: the "Needs attention" number does not match the rows.** The badge counts open issues only (W:615), but rows also include site health and capacity items (H:3195-3258), so it can read 0 above a list of problems. *Change:* count what is listed.
- **Medium, all roles: the sidebar can say everything is fine when status is unknown.** `sidebarAttention` does not check `OperationsError` (H:3282-3308), and the default labels are "All services healthy" and "Healthy" (ATT:311, 324). Home itself says "Current status is unavailable" in that case (W:618). Customers also get this server-wide claim about services they cannot see. *Change:* add an "Unknown" state and scope the wording to "Your websites are healthy".
- **Medium, all roles: capacity ignores disk, traffic and mailboxes.** Only domains, subdomains, databases and backups are considered (ATT:397-400). Usage alerts are loaded but only mail ones are displayed (MW:40, 132; `web/mail_helpers.go`:505-518). A subscription at 99% disk does not appear in Home's capacity panel. *Change:* add disk and traffic first; they cause the most outages.
- **Medium, all roles: capacity items appear twice,** in "Needs attention" and in "Capacity pressure" directly below (H:3240-3256, W:648-651). *Change:* keep them in one place.
- **Medium, customer and reseller: the subtitle is written for administrators.** "Server health, work that needs attention, and capacity at a glance." (W:509), although System pulse is admin only (W:542). *Change:* role-specific subtitle.
- **Low, all roles: the four stat cards are plain counts.** They are not links (W:657-662). "Provisioned MariaDB resources" ignores PostgreSQL. The backup count is not filtered to the customer in Support View, unlike the others (W:660), and the query behind it is capped at 50 for non-admins (ST:222). *Change:* link them, show used against limit, and fix the scope.
- **Medium, reseller: My Resources shows only plan maximums.** It has no usage (W:4225-4234), though it promises "the committed customer resources inside it" (W:4226) and its tile promises "current consumption" (W:471). A reseller cannot see how much they have left to sell. *Change:* show used, committed and maximum for each limit.

### Inferences
- A disk problem may still reach Home as an operations issue. No disk or quota condition was found in the operations package, so this looks unlikely but is not proven.

### Gaps
- Actual Home content with real data was not viewed.

---

## 4. Create flows

### Takeaway
The main flows are already short and well defaulted. The problems are duplicate entry points, six names for the same action, and fields that appear when they do not apply.

### Cited Findings

| Flow | Visible fields | Notes |
|---|---|---|
| Add website (`/sites/new`), PHP | about 6 | Subscription hidden when there is only one (SC:174-187); PHP version defaults to "Subscription default" (SC:86) |
| Add website, WordPress | about 6 | Adds title and email; own password is behind a disclosure (SC:111-120) |
| Quick add (drawer) | 4 | Domain, subscription, PHP, SSL (W:4558-4581) |
| Add customer (drawer) | 6 | W:4592-4594 |
| Add subscription | about 17 total, about 11 visible for new customer and site | W:3756-3910 |
| Add reseller | 7 | Inline at the page bottom (W:4152-4163) |
| Service plan | about 115 | See question 2 |

- **Medium, all roles: one action, six names.** "Add website" (W:514, 2752), "Add domain" (SC:10, W:4560), "Add Domain" (W:3083), "Add the first domain" (W:3092), "Create domain" (W:4577), "Quick PHP setup" (CP:101). *Change:* use "Add website" for hosting and "Add domain service" for alias, forward, DNS only and mail only.
- **Medium, all roles: two separate forms create a PHP website.** The page posts to `/websites` (SC:44) and the drawer posts to `/sites` (W:4561). The drawer is reached only from the palette (CP:100-103) and has no www or source choice. *Change:* remove the drawer.
- **High, new customer: the no-subscription path ends in an error.** The page tells them to ask their provider, then links "Review hosting resources" to `/my-resources` (SC:36-37). That route is not allowed for customers (S:1467), so they get "Action not allowed. You do not have permission to perform this action." (ERR:277). *Change:* link to `/subscriptions`, or show the provider's contact details.
- **Medium, customer: irrelevant notice on every website type.** "Node.js and Python require administrator setup. Contact your hosting provider with your domain and runtime." appears under PHP and WordPress too (SC:240-250, called at SC:123). *Change:* show it only for those types.
- **Medium, admin and reseller: password handling is uneven.** Add customer always shows Password, even when "Enable panel login" is off, and has no generator (W:4593). Reseller creation has no generator either (W:4152-4163). Databases have generate, reveal and copy (DB:9-13). *Change:* reuse the database password control, reveal it when login is enabled, or send an invitation link.
- **Low, admin: "Add customer" creates a contact only.** The usual need is a customer with hosting, offered as a small link (W:4593). *Change:* make "Customer with hosting" the main action.
- **Medium, customer: DNS setup asks for a "Server IPv4 address"** (W:2309). A customer usually does not know it. *Change:* prefill the server address and hide it under Advanced.

### Inferences
- "Add subscription" is the best form in the product and could serve as the single "New customer" flow for providers.

### Gaps
- Field counts were taken from templates; JavaScript hides or shows some fields by plan and type.

---

## 5. Long-running jobs, failures, confirmations, limits and permissions

### Takeaway
The operations centre is a strong base: most failures are findable in one click. The weak points are generic or raw error text, protected DNS actions that fail with a technical error page, limits that tell customers to do things they cannot do, and confirmations that do not name what will be lost.

### Cited Findings

**Errors**
- **High, all roles: protected DNS actions fail with an HTTP error page if the user has not confirmed their password first.** Reset returns status 428 with "Recent authentication is required" (`http/dns_template.go`:338-340). The error page falls to the default branch, giving the title "Precondition Required" (ERR:292-298). The step that prevents it, "Authorize protected changes", is a separate item in an overflow menu (W:2159, 2305), and the Reset dialog does not mention it (W:2306). *Change:* ask for the password inside the action's own dialog.
- **Medium, all roles: every permission error is the same sentence.** 403 is always "Action not allowed. You do not have permission to perform this action." (ERR:276-277). *Change:* say who can do it and how to ask.
- **Medium, all roles: raw backend text reaches users.** `LastError` is printed as stored for sites (ATT:94-101, W:814), certificates (CL:62), backups (BM:102-104), restores (BM:131-133) and subscription sync (W:2819). *Change:* map known causes to a plain sentence and a next step; put raw output under "Technical details".
- **Medium, all roles: site health titles use internal language.** "Configuration has not converged", "The applied configuration does not match the desired state.", action "Reconcile" (ATT:106-112). The "Reconcile" link only opens the Hosting tab; it does not reconcile anything (ATT:113). *Change:* "Your latest settings were not applied", action "Review settings".
- **Low, all roles: some messages ask the user to refresh.** "Backup queued. Refresh in a moment to see the updated status." and the same for restore and Valkey (S:4094, 4096, 4111). Other messages use automatic updates or link to Tasks. *Change:* point all of them at Tasks.

**Plan limits**
- **High, customer: limit messages give instructions they cannot follow.** "The domain limit is reached. Raise it on the plan, or on this subscription… Edit limits" (W:3102), "Raise the mailbox limit" (W:3549), and "Change or synchronize the service plan before creating another database." (W:2359). The linked tab then says "only the provider can change these values" (W:2985). *Change:* customers see "You have used 5 of 5 databases. Remove one or ask your provider to upgrade."; providers keep the edit link.
- **Low, all roles: the database form error is vague.** "quota exceeded. Review the selected subscription's database and storage limits." (S:2127) does not say which limit. *Change:* name the limit and current use.

**Confirmations**
- **Medium, admin and reseller: suspending a customer has two different descriptions.** Single: "Their panel access will be blocked." (W:2510). Bulk: "Suspend the selected customers and their hosted websites?" (W:2492). *Change:* state the same true consequence, with the number of websites affected.
- **Medium, all roles: some deletions do not say what is deleted.** "Delete this service configuration?" for FTP, SFTP and scheduled tasks (W:3593, 3597), "Delete this DNS record?" (W:2216). Removing a protected directory has no confirmation (W:1014). *Change:* name the object and the effect.
- **Medium, all roles: restore recommends a safety copy but does not offer one.** "A pre-restore safety point is recommended." (W:2435). The global and subscription dialogs do not mention it (H:2994-3001, BM:155). *Change:* a ticked "Back up the current site first" option in all three.

**Retry**
- Databases, SSL setup, WordPress, website removal and DNS sync each have a retry (DB:33, `web/subdomain_setup.templ`:36-38, W:1781, `web/site_removal.templ`:124, `web/dns_template.templ`:216). No retry was found in the Tasks or Issues lists (`web/operations.templ`:76-109, `web/static/operations.js`). **Medium:** the user has to find the owning page. *Change:* add a retry or "Open and retry" action to the failed task.

### Inferences
- Status 5xx messages written with useful detail, such as "Mail queue temporarily unavailable. Refresh the queue to try again.", are replaced by the generic "Something went wrong" when sent as 5xx (ERR:292-293). The rule is confirmed; the status code of each message was not checked.

### Gaps
- What suspending a customer really does to websites was not traced in the provisioning code.
- The contents of the issue detail dialog are built in JavaScript and were only partly read.

---

## 6. Terminology and jargon

### Takeaway
"Domain" and "website" are used almost equally for the same thing, one limit has three labels, and customers regularly meet internal words such as "convergence" and "reconcile".

### Cited Findings

Approximate counts of visible-looking text in the 42 non-generated templates (pattern match, so indicative only):

| Group | Counts |
|---|---|
| Object | domain 237, website 198, site 101 |
| Person | customer 78, client 11, subscriber 6 |
| Turning off | disable 40, suspend 13, retire 5, deactivate 3 |
| Removing | remove 54, delete 39, uninstall 7 |
| Internal words | converge 21, synchronise/synchronize 17, reconcile 9, entitlement 7, desired or applied 20 |

- **Medium, all roles: website or domain.** The sidebar says "Websites" or "Websites & Domains" (W:240-280), the page heading says "Domains" (S:1481), and the back link says "Back to websites" (SC:11). *Change:* "website" for something hosted, "domain" for the name and DNS.
- **Medium, admin and reseller: one limit has three labels.** The same maximum is "Websites" (W:4342), "Domains" (W:3618) and "Sites" (W:4119, 4231). Traffic is "Monthly traffic" (W:3617) and "Bandwidth" (W:3971).
- **Medium, admin and reseller: "Subscriber" for a customer** (W:2594, 2599, 2612, 2845). *Change:* "Customer" everywhere. "Provider" also means admin, reseller and owner in different places (W:4132, W:2517-2524).
- **Low, admin: plans "Retire" (W:4062) but add-ons and reseller plans "Deactivate"** (W:4100, 4118).
- **Low: spelling is mixed.** "synchronised" (S:4133) beside "Synchronize now" (W:2747).
- **Medium, all roles: "Issue with ACME"** (CL:71-72), confirmed by "Request an ACME certificate for…". It reads like an error report. Website creation calls the same thing "Secure with free SSL" (SC:161). *Change:* "Get free SSL certificate".

**Jargon that customers can see**

| Text | Where | Suggested |
|---|---|---|
| "Convergence" | W:1027, 3125, 3135 | "Status" |
| "Save & reconcile" | W:1063-1064 | "Save changes" |
| "Structured nginx controls with subscription inheritance and safe validation." | W:1023 | "Control how your website is served." |
| "Explicit TLS only · passive ports 49152–49252" | W:988 | Move to connection details |
| "bcrypt-hashed and write-only" | W:1018 | "Passwords cannot be viewed after saving." |
| "Subscription chroot with a domain start directory" | W:1001 | "Access is limited to this subscription's files." |
| "Read-only bounded access to Nakpanel-managed log sources." | W:1171 | "View your website's logs." |
| "Initialize DNS to instantiate the current global template" | W:2308 | "Create the standard DNS records for this domain." |
| "No system account has converged for this subscription yet." | W:3146 | "Your hosting account is still being set up." |
| "Provisioning state is current" | W:2379 | "Ready" |
| "Enable Stalwart mail service…" | MW:145 | "Turn on email for this domain" |
| "Hosting service settings saved and reconciliation queued." | S:4114 | "Saved. Changes apply in a moment." |

- **Medium, all roles: raw status values are printed.** `statusPill(state)` prints whatever it receives (W:315), and the website status filter lists raw values (DI:47-48). *Change:* route all states through one label function, as `subscriptionSyncStatusWord` already does for some.

### Inferences
- The operations centre and website-creation copy are clearly newer and plainer. The older pages can be brought to that standard with a word list, not a redesign.

### Gaps
- Counts are approximate and include some non-visible strings.

---

## 7. Search and the command palette

### Takeaway
The palette is a strong feature, with tool jumps such as "example.com php". It is missing the provider's own objects, most page destinations and most create actions.

### Cited Findings
- **Indexed:** websites, databases, subscriptions (name and plan name), mail domains, mailboxes, customers by email and display name (ST:320-343). Results are scoped by role; customers are left out in Support View (ST:343).
- **Medium, admin and reseller: not indexed.** Resellers, service plans, add-ons, customer company name, DNS records, mail aliases, FTP and SFTP accounts, scheduled tasks, backups and settings pages. *Change:* add resellers, plans and company first.
- **Medium, admin and reseller: customers can be pushed out of results.** All types share a limit of 8, ordered by type, with websites first and customers fourth (ST:321, 342, 346; S:1492-1520). A search for "acme" with eight matching websites hides the customer Acme. *Change:* limit per type and group the results.
- **Medium, all roles: quick actions are few.** Present: Add website, Quick PHP setup, Add customer, Server Components, Tools & Settings, Activity, Account security, theme and sidebar toggles (CP:87-177). Missing: Add subscription; create a mailbox, database or backup; and page jumps to Customers, Subscriptions, Service Plans, Resellers, Mail and Backups. *Change:* build this list from the same source as the sidebar and the settings directory.
- **Low, all roles: current-domain shortcuts cover 11 of 19 tools** (CP:182-194). Typed aliases do cover the rest (CP:4-24).
- **Low, all roles: two search surfaces.** The top bar has an inline search box and a palette button (W:323-333). *Change:* let the box open the palette.

### Inferences
- The settings directory already has keywords for every entry (SD:16-70), so indexing it in the palette should be cheap.

### Gaps
- Ranking quality and speed were not tested.

---

## 8. What power users lack

### Takeaway
Websites and backups have proper list tools; customers, resellers and subscriptions do not. There is no export and no saved view anywhere.

### Cited Findings

| List | Search | Filter | Sort | Bulk | Paging |
|---|---|---|---|---|---|
| Websites (DI:29-185) | Yes | Subscription, status, health | Table view only (DI:132); Cards view has none | **No** | Show more |
| Customers (W:2478-2497) | **No** | **No** | **No** | Activate, suspend | **No** |
| Resellers (W:4127-4164) | **No** | **No** | **No** | Activate, suspend | **No** |
| Subscriptions (W:2552-2641) | Yes | **No** plan or status | **No** | Plan, customer, status | **No** |
| Hosting plans (W:3994-4082) | Yes | Provider, status | **No** | Activate, retire | **No** |
| Reseller plans (W:4106-4124) | **Shown but does nothing** | **Same** | **No** | Activate, deactivate | **No** |
| Databases, global (DB:46-73) | **No** | **No** | **No** | **No** | **No** |
| Email addresses, per site (MD:93-125) | Yes | No | No | No | No |
| Backups, global (BM:169-222) | Yes | Website | No | No | Show more |
| Backups, subscription (BM:71-128) | Yes | Domain | No | Remove | Pages of 50 |
| Activity (`web/operations.templ`:50-71) | Yes | Status only | No | No | Show more |

- **High, admin: customers and resellers have no search, filter, sort or paging.** This will not hold up past a few dozen accounts. *Change:* apply the existing `[data-np-list]` controller, used today only at DI:29 and BM:169.
- **Medium, admin: the reseller-plan search and filters do nothing.** The toolbar is shown for that tab (W:4018-4026), but the table loops over every plan (W:4120). The matching function is used only on the duplicate `/reseller-plans` page (W:4195). *Change:* apply the filter.
- **High, admin and reseller: a customer's details cannot be edited.** The profile is read-only (W:2505), and the only customer actions are create, enable login, change status and move provider (S:416-419, S:491). Correcting an email, company or note is not possible in the panel. No route to delete a customer or subscription was found either. *Change:* add edit, and a guarded delete with a removal preview like the website one.
- **Medium, admin and reseller: no export.** No CSV or download was found for customers, subscriptions, usage or activity. Providers need this for billing and audits.
- **Medium, admin and reseller: no saved views.** Only the cards or table choice is remembered (`web/static/domains.js`:274-281). *Change:* start with shareable filter addresses; websites already do this for subscription (`web/static/domains.js`:80).
- **Medium, admin and reseller: no bulk actions on websites,** such as suspend, change PHP, issue SSL or back up.
- **Medium, admin: Activity has no date, severity or user filter** (`web/operations.templ`:54-63).
- **Low, all roles: few shortcuts and no help.** Found: ⌘K, `[` for the sidebar (`web/static/app.js`:5360) and arrow keys. No `/` for search and no `?` list. *Change:* add both.

### Inferences
- The list controller is generic, so most of this table is template work.

### Gaps
- The Valkey and Git lists were not assessed.

---

## Already done well (do not recommend again)

- **One shell** with a visible role and scope, and a Support View banner with an exit on every page (W:202-228, 353-361).
- **Home "Needs attention"** with severity and a link for each item, plus live System pulse for admins (W:542-646).
- **Operations centre:** Issues, Tasks, History and Inbox; Tasks and Notifications in the top bar; a detail dialog with a link to the right settings page by role (`web/operations.templ`, `web/operations_settings.go`:19-90); email preferences.
- **Command palette** with recents and "domain plus tool" jumps (CP:44-85).
- **Settings directory** with descriptions, keywords and a filter (SD:16-70).
- **Website creation:** sensible defaults, plan-based reasons why a type is unavailable (`web/website_choices.go`:22-50), live progress, "Retry SSL only", and deployment checklists for blank, ZIP, Git, Laravel and WordPress (`web/launch.templ`).
- **Add subscription:** customer, plan and first website in one form with a live summary (W:3756-3910).
- **Website removal:** shows what is removed and what is kept, keeps databases and backups by default, asks for typed confirmation where needed, and focuses Cancel first (`web/site_removal.templ`:44-98).
- **Backup removal and recovery:** impact preview and acknowledgement (BM:8-30), browse and restore a single missing file (BM:309-372), clear rotation wording.
- **Databases at site level:** password generate, reveal and copy; connection details for Laravel, WordPress and PDO (DB:9-13, 133-157).
- **Mail at site level:** search, connection help, DNS status and delivery checks (MD:8-79, 93-125).
- **Plan editor safeguards:** clone, revision history, a preview of affected subscriptions, and an unsaved-changes bar.
- **Domain switcher** keeps the current tool when you change domain (DW:29-31).
- **Safe form errors:** the message returns to the form page without passing through the address (S:3960-3981), and unsafe server errors are hidden (ERR:292-293).

## Overall gaps

- Nothing was verified in a running panel. Visual hierarchy, responsiveness and speed belong to the other researchers.
- Partly read: PHP application (W:1224-1585), WordPress and file manager (W:1698-2105), Valkey forms (W:3345-3452).
- Absence claims (export, saved views, first-run guidance, customer edit and delete, shortcuts help) rest on searches of templates, scripts and the route table under several names.
