# Competing hosting panels and modern hosting dashboards: UI and UX comparison (research date 23 Dec 2026)

Labels used on findings: **[Docs]** vendor documentation or changelog, **[Vendor claim]** vendor marketing or self-reported figure, **[User]** user post or review, **[Snippet]** seen only in a search-result extract, page not opened, so treat as lower confidence. Pages were read through a tool that extracts and summarises text, so counts of forum posters are close tallies, not audited figures. User complaints are paraphrased unless in quotation marks. Items older than 2024 carry their date.

## 1. How do traditional panels organise navigation, what changed in recent redesigns, and why?

### Takeaway
The market is moving from long feature grids to a short set of goal-based areas plus a command palette. cPanel's new Meridian theme (opt-in from September 2026) is the clearest case: six areas in place of a 100+ tool grid. Vendors mostly cite "easier to find things" and rarely publish evidence that a redesign worked.

### Cited Findings

**Navigation model by product**

| Product | Organising model | Source |
|---|---|---|
| cPanel Jupiter | Feature-first: grouped tool grid (Tools page) plus a Solutions page of top support questions | [cPanel blog, Jul 2021](https://www.cpanel.net/blog/products/introducing-jupiter-a-new-look-for-cpanel/) |
| cPanel Meridian | Goal-first: Websites, Email, Files, Databases, Security, Performance, plus a dashboard | [cPanel docs](https://docs.cpanel.net/cpanel/meridian/getting-started/welcome-to-meridian/) |
| Plesk Obsidian | Subscription and domain-first: each domain is a card with tabs (Dynamic List), with separate Service Provider and Power User views | [Plesk forum](https://talk.plesk.com/threads/active-list-will-be-discontinued-and-replaced-by-dynamic-list-starting-march-2024.370757/), views [Snippet] from [Plesk admin guide](https://docs.plesk.com/en-US/obsidian/administrator-guide/70562/) |
| Hostinger hPanel | Asset-first: Home, Websites, Domains, Emails, Agency Hub; then apps, AI agents, dev tools | [Hostinger changelog, 6 May 2026](https://www.hostinger.com/changelog/hpanel-sidebar-navigation-reorganized-into-grouped-sections) |
| Enhance | Customer, then website: customer area groups Websites, Emails, Logs, Packages, Users, Integrations | [hosting.com KB (a host, not Enhance itself)](https://kb.hosting.com/docs/from-cpanel-to-enhance-everything-you-need-to-know) |
| CloudPanel | Site-first: each site has tabs for Settings, Vhost, Databases, Varnish, SSL/TLS, Security, SSH/FTP, File Manager, Cron, Logs | [Snippet] [CloudPanel demo](https://demo.cloudpanel.io/site/www.domain.com/settings) |
| HestiaCP | Feature-first: top tabs such as Web, DNS, Mail; admins get a Users tab with packages | [Snippet] [Web](https://hestiacp.com/docs/user-guide/web-domains), [Mail](https://hestiacp.com/docs/user-guide/mail-domains), [DNS](https://hestiacp.com/docs/user-guide/dns), [Packages](https://hestiacp.com/docs/user-guide/packages) |
| aaPanel | Feature-first: left sidebar whose sections hold separate tabs, all sections unfolded on one dashboard, no global search | [ispmanager blog, Dec 2025 (a competitor)](https://www.ispmanager.com/blog/aapanel-vs-ispmanager-interface-features-cost) |
| ISPConfig | Module-first: top bar with Home, Client, Sites, Monitor, Tools, System; visible modules depend on the user's permissions | [Snippet] [HostKey guide](https://hostkey.com/documentation/marketplace/hosting_control_panels/ispconfig/), [forum](https://forum.howtoforge.com/posts/466540) |
| DirectAdmin | Role-first: a level switch (Admin, Reseller, User) changes the whole menu | [Snippet] [DirectAdmin demo page](https://directadmin.com/demo.php), [Akamai guide](https://www.akamai.com/cloud/guides/creating-accounts-on-directadmin/) |

**cPanel: Jupiter (2021) to Meridian (2026)**
- Meridian was announced 17 Aug 2026 as an opt-in theme in cPanel v138 from September. cPanel says it reorganises the product around user goals instead of a long list of tools, citing community feedback and AI-era app building. It publishes no usability-test results. [Vendor claim] — [cPanel blog](https://www.cpanel.net/blog/products/meridian-a-new-cpanel-user-experience/)
- cPanel's 2025 survey (3,300 completed responses) ties directly to it: 15.5% of "one thing to change" answers asked for UI modernisation; dark mode was the most requested cosmetic change; WHM sidebar navigation, mobile use and task efficiency recurred. NPS was 28 (45.9% promoters, 17.8% detractors). 92.7% of respondents were long-term users, so newcomers are under-represented. [Vendor's own survey] — [cPanel survey results](https://www.cpanel.net/blog/announcements/cpanel-whm-2025-survey-results)
- The Meridian dashboard leads with an "Action Required" list, each item with its own fix action, then dismissible suggested actions, then disk and bandwidth against limits, then a summary of SSL, two-step verification, domains, email, databases and backups. — [cPanel docs](https://docs.cpanel.net/cpanel/meridian/getting-started/navigating-meridian/)
- Its frame is a collapsible left sidebar plus a fixed header holding search, theme switch, help, notifications and display settings. The palette has a "Browse all commands" list, so people can see what it can do. — [cPanel docs](https://docs.cpanel.net/cpanel/meridian/getting-started/navigating-meridian/)
- Jupiter remains supported beside it, for advanced and rarely used tools. Accounts can switch back from the header, but accounts created on Meridian cannot switch themselves. — [Meridian release notes](https://docs.cpanel.net/release-notes/meridian-release-notes/), [cPanel docs](https://docs.cpanel.net/cpanel/meridian/getting-started/welcome-to-meridian/)
- Later notes show early gaps being filled: search and sorting in more lists (30 Nov 2026), 25 table rows by default (3 Nov), an Email Forwarders tab (3 Dec). — [Meridian release notes](https://docs.cpanel.net/release-notes/meridian-release-notes/)
- A guest article written by cPanel for a host concedes some Git, email and domain functions may still need the classic theme, without listing them. — [Contabo blog, Oct 2026](https://contabo.com/blog/cpanel-meridian-vps-customers/)

**Plesk Obsidian**
- Plesk retired its older Active List view in favour of Dynamic List. The stated reason was cost: two views double development and testing for each release (Sep 2023). Staff also said the design unclutters the domain card, accepting that some options take more clicks. — [Plesk forum, page 1](https://talk.plesk.com/threads/active-list-will-be-discontinued-and-replaced-by-dynamic-list-starting-march-2024.370757/)
- Staff said new users strongly prefer Dynamic List; no figures were given. [Vendor claim, Oct 2023] — [Plesk forum, page 3](https://talk.plesk.com/threads/active-list-will-be-discontinued-and-replaced-by-dynamic-list-starting-march-2024.370757/page-3)
- Recent interface work is led by accessibility: screen-reader and ARIA support (18.0.74, Nov 2025), then an overhaul of about 200 frequently used pages with keyboard navigation, clearer focus and 200% scaling (18.0.77, 31 Mar 2026). — [Plesk change log](https://docs.plesk.com/release-notes/obsidian/change-log/)
- The default theme for new installs changed from Light to Contrast in 18.0.79 (23 Jun 2026). — [Plesk change log](https://docs.plesk.com/release-notes/obsidian/change-log/). The reason given was WCAG 2.1 AA and European Accessibility Act contrast rules. [Snippet] — [Plesk forum](https://talk.plesk.com/threads/switch-to-contrast-theme.395125/latest)
- Database management was redesigned with drawers in April 2025 (18.0.69). — [Plesk change log](https://docs.plesk.com/release-notes/obsidian/change-log/)

**Hostinger hPanel**
- 6 May 2026: the flat sidebar became labelled groups, and Billing and Account sharing moved to the profile menu, to keep the sidebar to core items. — [Hostinger changelog](https://www.hostinger.com/changelog/hpanel-sidebar-navigation-reorganized-into-grouped-sections)
- 21 Jul 2026: Home moved from an asset list to an AI chat with promotions and nudges. No results published. — [Hostinger changelog](https://www.hostinger.com/changelog/new-ai-powered-home-with-product-discovery)
- 6 Aug 2026: service cards were redone because owned and not-yet-set-up services looked identical and needed a click to tell apart. Cards now show quick actions, a set-up invitation, or one-click Renew by state. — [Hostinger changelog](https://www.hostinger.com/changelog/business-section-refresh-on-hpanel-homepage)

**Enhance**
- 30 Nov 2026 (12.29.0): end-user menu reorganised, with PHP tools and SSH/cron given their own pages and the "Developer tools" group removed. 19 Oct 2026 (12.26.0): "Users" became "Team" and "Packages" became "Subscriptions". — [Enhance release notes](https://enhance.com/support/release-notes)

**DirectAdmin, HestiaCP, ISPConfig, aaPanel**
- DirectAdmin's Evolution skin lets admins add, remove and reorder menu items, colours, logos and help links. Admin changes flow down to resellers and users, and a reseller's own changes override them for that reseller's users. — [DirectAdmin docs](https://docs.directadmin.com/directadmin/skins-and-templates/evolution.html)
- DirectAdmin removed Evolution's Hybrid layout (1.672) and gave plugins their own page (1.681, Aug 2025); its older Enhanced skin is no longer actively maintained (1.702, 18 May 2026). [Snippet] — [1.672](https://docs.directadmin.com/changelog/version-1.672.html), [1.681](https://docs.directadmin.com/changelog/version-1.681.html), [1.702](https://docs.directadmin.com/changelog/version-1.702.html)
- HestiaCP: a 2020 thread criticised typography, CSS and mobile layout, and a maintainer agreed improvement was needed; another user liked that it avoided the standard sidebar look. (Older: Aug 2020) — [Hestia forum](https://forum.hestiacp.com/t/hestia-cp-design-and-front-end/1416)
- ISPConfig: users build replacement dark and wide themes, and an incompatible theme can be ignored or break the interface after an upgrade. [Snippet, mostly 2022–2024] — [HowtoForge thread](https://forum.howtoforge.com/threads/alternative-design-not-used-despite-set-as-default.94434/), [wide dark theme](https://forum.howtoforge.com/posts/451488)

### Inferences
- Grouping by goal is the convergent answer, but vendors keep an escape route (Jupiter, WHM, Expert Mode). A panel with no legacy users can skip the dual interface and its cost, which is the reason Plesk gave for dropping its second view.
- Moving billing and account items out of the main menu is a cheap way to shorten it.
- Accessibility is now a purchasing and legal driver in this market, not only good practice.

### Gaps
- No vendor published before-and-after task times, error rates or support-ticket counts for a redesign.
- InMotion Hosting's Meridian review and Plesk's article explaining the Domains redesign both refused automated access, so they were not read.
- aaPanel and ISPConfig evidence is thin: it comes from a competitor's blog, a host's guide and forum extracts. No redesign announcement was found for either.

## 2. Which patterns stand out in modern dashboards?

### Takeaway
The strongest patterns are a command palette, one navigation shape at every level, an overview that leads with state, logs that open themselves and explain failures, and warnings before a limit is hit. Forge and Vercel moved in opposite directions (sidebar to tabs, tabs to sidebar), so grouping and consistency matter more than which bar is used.

### Cited Findings

**Navigation**
- Laravel Forge (1 Oct 2025) replaced one long sidebar with tabs. Server tabs: Overview, Sites, Storage, Processes, PHP, Observe, Settings. Site tabs: Overview, Deployments, Processes, Commands, Network, Observe, Domains, Settings. Reasons given: the interface was 11 years old and features were getting hard to find. — [Laravel blog](https://laravel.com/blog/everything-you-need-to-know-about-the-new-forge-laravel-vps)
- Forge permanently redirected old addresses to the new ones and made breadcrumb items real links so Cmd/Ctrl+click works. — [Forge changelog, Oct 2025](https://laravel.com/forge/docs/changelog.md)
- Vercel (full rollout 26 Feb 2026) moved horizontal tabs into a resizable, hideable sidebar, with the same items at team and project level, ordered by common workflows, a one-click switch between team and project versions of a page, and a floating bottom bar on mobile. It ran a January opt-in beta first. — [Vercel changelog](https://vercel.com/changelog/dashboard-navigation-redesign-rollout)
- Cloudflare merged its Zero Trust and main navigation on 12 Oct 2026. — [Cloudflare changelog](https://developers.cloudflare.com/changelog/post/2026-10-12-unified-dashboard-navigation/). Its earlier Cloudflare One change let search find pages by old or new names. [Snippet] — [Cloudflare changelog](https://developers.cloudflare.com/changelog/post/new-cloudflare-one-navigation-and-product-experience/)
- Coolify v4.3.0 (12 Aug 2026) shipped a redesign with clearer navigation, DNS checks, automatic Cloudflare DNS setup, better global search and mobile layouts, and removed deploy confirmation dialogs. — [Coolify release](https://github.com/coollabsio/coolify/releases/tag/v4.3.0)

**Command menus**
- Cmd/Ctrl+K is present in Forge ([changelog](https://laravel.com/forge/docs/changelog.md)), cPanel Meridian, which also opens it with `/` ([docs](https://docs.cpanel.net/cpanel/meridian/getting-started/welcome-to-meridian/)), Railway [Snippet] ([docs](https://docs.railway.com/overview/keyboard-shortcuts)) and Render since Dec 2024 [Snippet] ([changelog](https://render.com/changelog/enhanced-navigation-in-the-render-dashboard)).
- Forge's follow-up fixes show what a palette needs: accurate partial matching, 10 results per type, archived servers hidden, Cmd/Ctrl+click to open several, correct key labels on Windows and Linux, and no stale results after switching site. — [Forge changelog](https://laravel.com/forge/docs/changelog.md)

**Overview pages**
- Replit's production page puts status, visibility, address, last publisher and resource size in one block. — [Mobbin screen](https://mobbin.com/screens/ec22e467-8404-4466-829d-946702ed4381)
- Databricks Apps shows app status beside the address, with the latest failed deployment's cause and suggested fix inline on the overview. — [Mobbin screen](https://mobbin.com/screens/eaf425ff-773b-481e-bfa3-ca1061cfdbe2)
- Enhance added Quick Links (Jul 2026), clone-to-staging in the header area (Jan 2026) and PHP version in the overview table (Nov 2026) to its website dashboard. — [Enhance release notes](https://enhance.com/support/release-notes)

**Deploy and job logs**
- Forge opens the log automatically when a deployment starts (Dec 2025), and added search, full screen, scroll-back and live tailing to log viewers (Jul 2026). Failure alerts clear themselves after a successful deployment (Jul 2026). — [Forge changelog](https://laravel.com/forge/docs/changelog.md)
- Netlify's "Why did it fail?" reads the relevant part of the build log and suggests a fix, free of credits; owners can turn it off and are told to check its accuracy (launched Mar 2024). [Snippet] — [Netlify docs](https://docs.netlify.com/resources/troubleshooting/fix-a-failed-deploy/)
- Webflow Cloud shows a deployment as four named steps while it runs. — [Mobbin screen](https://mobbin.com/screens/bc3d171e-d328-43ef-89b6-8c8111556ee0). Its history table separates build status and time from deploy status and time. — [Mobbin screen](https://mobbin.com/screens/984f1e36-c161-4bb9-a323-97efd23170dd)
- Coolify added a copy button for deployment and runtime logs. [Snippet] — [beta.456](https://github.com/coollabsio/coolify/releases/tag/v4.0.0-beta.456)

**Health and rollback**
- Forge checks sites from London, New York and Singapore, and uses heartbeats to catch scheduled jobs that fail silently. — [Forge changelog](https://laravel.com/forge/docs/changelog.md)
- Vercel's Instant Rollback starts from the production tile on the overview and takes effect in seconds; docs warn it does not undo database writes or changed environment variables. [Snippet] — [Vercel docs](https://vercel.com/docs/instant-rollback)

**Usage and limits**
- Cloudflare warns at 85% of the DNS record quota and says whether the limit belongs to the zone or the account (6 Oct 2026). — [Cloudflare DNS changelog](https://developers.cloudflare.com/changelog/product/dns/)
- cPanel Meridian's bandwidth bar turns yellow at 75% and red at 90%, and each metric card says how often it refreshes. — [cPanel docs](https://docs.cpanel.net/cpanel/meridian/performance/checking-traffic-and-resource-usage/)
- Braintrust keeps a small plan-usage meter at the foot of the sidebar with a link to plans. — [Mobbin screen](https://mobbin.com/screens/444cc680-3525-4126-b887-7ec14236c50d)

**Destructive actions**
- Forge scales friction: a confirmation step for destructive commands (Nov 2025), password re-entry to restore a database (Oct 2025) or change a role (Jul 2026), and typed-name dialogs where the name can be copied (Jul 2026). — [Forge changelog](https://laravel.com/forge/docs/changelog.md)
- n8n's delete dialog states what the project contains before asking. — [Mobbin screen](https://mobbin.com/screens/cc1d6d58-f937-4c3b-9886-daadb1db0515). Braintrust asks for the typed name but leaves the delete button blue, so it does not look dangerous. — [Mobbin screen](https://mobbin.com/screens/4049c16f-efb4-4a46-b850-52aabe69d58b)

- cPanel Meridian puts certificate removal in a "Danger Zone" under an Advanced tab. — [cPanel docs](https://docs.cpanel.net/cpanel/meridian/security/managing-ssl-certificates/)

**Empty states**
- Forge changed a message that said there were no recipes to one that says the search found none (Nov 2025). — [Forge changelog](https://laravel.com/forge/docs/changelog.md)

### Inferences
- Coolify dropping deploy confirmations while Forge adds friction to restores suggests the right rule: no dialog for repeatable, reversible work; strong checks for data loss.
- "No data yet" and "nothing matches" need separate messages.

### Gaps
- No vendor publishes command palette usage rates. The case for it rests on adoption, not measured effect.
- Ploi and RunCloud results were undated or old (Ploi's redesign appears to be from 2023), so they are left out of the comparison.

## 3. What do real users complain about most?

### Takeaway
The most repeated complaint after any redesign is extra clicks and lost density for people managing many sites. Next come dated looks, slowness, small or low-contrast text, and vague errors. Praise is also common, so the complaint is less "this is ugly" than "my daily job got slower".

### Cited Findings

**Extra clicks and hidden functions**
- Plesk's Active List retirement thread (Jul 2023 to Apr 2024, 94 posts): by my tally roughly 20 or more distinct users criticised the replacement and no community member clearly supported it; the supporters were staff. Themes: functions grouped into sub-menus, features missing, wasted space, slow loading of each row. (Older: 2023–24; a complaint thread attracts objectors) — pages [1](https://talk.plesk.com/threads/active-list-will-be-discontinued-and-replaced-by-dynamic-list-starting-march-2024.370757/), [2](https://talk.plesk.com/threads/active-list-will-be-discontinued-and-replaced-by-dynamic-list-starting-march-2024.370757/page-2), [3](https://talk.plesk.com/threads/active-list-will-be-discontinued-and-replaced-by-dynamic-list-starting-march-2024.370757/page-3), [4](https://talk.plesk.com/threads/active-list-will-be-discontinued-and-replaced-by-dynamic-list-starting-march-2024.370757/page-4), [5](https://talk.plesk.com/threads/active-list-will-be-discontinued-and-replaced-by-dynamic-list-starting-march-2024.370757/page-5)
- One Plesk user wrote "it takes now 3 clicks to get to the list of email addresses", against two before. A Plesk administrator agreed and classed it as Critical. (Older: Sep 2021) — [Plesk forum](https://talk.plesk.com/threads/how-to-click-from-classic-list-into-active-view-instead-of-dynamic-view.362047/)
- A link that appeared only on hover was reported as missing by a Plesk user, who asked for a visible menu item (Feb 2024). — [Plesk forum, page 5](https://talk.plesk.com/threads/active-list-will-be-discontinued-and-replaced-by-dynamic-list-starting-march-2024.370757/page-5)
- For hosts with 900 to 1,300 domains, one expert user said the plain list gives the best overview. (Older: Mar 2020) — [Plesk forum](https://talk.plesk.com/threads/dynamic-list-feedback.354992/)

**Finding resources, small text, contrast**
- Coolify's own feedback thread for its redesign (Aug–Sep 2026), 21 visible commenters: 6 positive, 9 neutral, 6 negative (my reading; 26 items were hidden). Pagination and finding resources came up 5 times, small or faded text 3, custom colours 3, missing or unclear actions 3. A configurable page size followed. — [Coolify issue 11195](https://github.com/coollabsio/coolify/issues/11195)

**Dated look, speed, vague errors (Plesk reviews)**
- Sixteen distinct Plesk reviews on AWS Marketplace, dated Jan 2024 to Nov 2026, tallied across two pages: 13 praise the interface; 4 mention sluggishness or heavy resource use; 4 mention complexity or unclear errors; 3 call it dated; 2 say the mobile version needs work. — [page A](https://aws.amazon.com/marketplace/reviews/reviews-list/B01N9MOK9H?page=8), [page B](https://aws.amazon.com/marketplace/reviews/reviews-list/prodview-7htiarvw7cace)
- G2's 2026 theme summary for Plesk lists complex usability and "not user-friendly" at about five reviewers each, beside frequent praise. [Snippet] — [G2](https://www.g2.com/products/plesk/reviews)

**aaPanel**
- Trustpilot, 4.0 from 98 reviews; about 25 were readable. Four mention the interface (3 positive, 1 calling it messy), 4 praise ease of use, 4 complain about paid add-on or licence prices, 1 about marketing email. — [Trustpilot](https://ca.trustpilot.com/review/aapanel.com)

**cPanel**
- UI modernisation was 15.5% of "one thing to change" answers; only 7.7% said nothing needed changing. [Vendor's own survey] — [cPanel survey](https://www.cpanel.net/blog/announcements/cpanel-whm-2025-survey-results)
- Forum threads on Jupiter and the new WHM theme were split: critics disliked text-only items, long scrolling and a decorative red stripe; others preferred it. (Older: 2022) [Snippet] — [WebHostingTalk](https://www.webhostingtalk.com/showthread.php?t=1869629), [LowEndTalk](https://lowendtalk.com/discussion/180436/cpanel-user-interface-the-jupiter-theme-buggy-and-painful-to-use)

**Modern dashboards are not immune**
- DigitalOcean: Droplet list lost functions in the new interface (26 Jan 2026, 3 votes); sidebar has two scrollbars and no icons (3 votes); a request to remove the AI Assistant button (9 votes). Small numbers. — [new UI idea](https://ideas.digitalocean.com/interfaces/p/i-dont-like-the-new-ui), [interface ideas](https://ideas.digitalocean.com/interfaces)
- Vercel: a March 2026 post asked for the top menu back after the move left; staff said the new layout is the default. One poster only. — [Vercel community](https://community.vercel.com/t/feedback-on-dashboard-layout/35367)

**AI**
- 57 of 1,727 respondents (3.3%) to cPanel's AI question opposed it, over privacy, cost and forced adoption. [Vendor's own survey] — [cPanel survey](https://www.cpanel.net/blog/announcements/cpanel-whm-2025-survey-results)

### Inferences
- Theme frequency across these sources, most to least: extra clicks or hidden functions; slowness; dated look; hard-to-scan lists; small or faint text; vague errors; mobile.
- Two audiences conflict. Newcomers like uncluttered cards; operators with hundreds of domains want a dense list with one-click actions. One layout with a density or column choice serves both better than two separate views.

### Gaps
- Reddit blocks these tools, and G2, Capterra, WebHostingTalk, LowEndTalk and Cloudways' feedback board returned access errors. r/webhosting, r/selfhosted and r/sysadmin are therefore **not covered**.
- Plesk's old UserVoice board is gone; a forum notice points to a new board. [Snippet] — [Plesk forum](https://talk.plesk.com/threads/request-and-or-vote-for-new-features-http-plesk-uservoice-com.281902/latest)
- No complaints about Hostinger upselling could be sourced, though its own changelog confirms promotions on Home.

## 4. How do they handle the common jobs?

### Takeaway
Best practice is to let a site go live on a temporary address, show exactly which DNS record is wrong, and put the failure reason beside the retry button. Backup restore is the weakest job everywhere: Plesk's documentation says it overwrites without asking, and cPanel's newest theme still asks users to type archive paths.

### Cited Findings

**Adding a first site**
- Hostinger: about nine actions. Choose new or existing site, choose type (AI builder, WordPress, PHP/HTML, web app), choose a domain or continue on a temporary one, then point DNS. — [Hostinger help](https://www.hostinger.com/support/1583214-how-to-add-a-website-in-hostinger/)
- cPanel Meridian: Guided Setup covers domain, site and email in one flow, with three entries (guided, move an existing site, expert). It skips DNS prompts when the domain already points at the server and can be run again. The under-ten-minutes figure is a design goal, not a measured result. [Vendor claim] — [cPanel blog](https://www.cpanel.net/blog/products/meridian-a-new-cpanel-user-experience/), [docs](https://docs.cpanel.net/cpanel/meridian/getting-started/welcome-to-meridian/)
- Plesk: one Add Domain screen offers blank site, upload, WordPress or Git, with a registered or generated temporary name. [Snippet] — [Plesk docs](https://docs.plesk.com/en-US/obsidian/customer-guide/websites-and-domains/domains-and-dns/adding-and-removing-domains.65150/)
- Forge gives every site a free HTTPS address at once and advises against using it in production. — [Forge docs](https://laravel.com/forge/docs/sites/domains.md)
- Enhance: adding a customer is three steps, and the website step can be skipped until a domain exists. — [hosting.com KB](https://kb.hosting.com/docs/from-cpanel-to-enhance-everything-you-need-to-know)

**Mailbox and client setup details**
- cPanel Meridian: five steps to reach device setup, passing through Webmail. The page then offers downloadable Apple profiles, automatic discovery for Outlook and Thunderbird, exact server names and ports, and a form that emails instructions to a phone. — [cPanel docs](https://docs.cpanel.net/cpanel/meridian/email/connecting-email-to-a-mail-client-or-device/)
- Creating the mailbox in Meridian takes six steps. Instead of setting a password, the admin can send a login link so the user sets their own, and can email login details on creation. — [cPanel docs](https://docs.cpanel.net/cpanel/meridian/email/managing-email-accounts/)
- Jupiter reaches the same page from a Connect Devices link beside each account. [Snippet] — [cPanel docs](https://docs.cpanel.net/cpanel/email/set-up-mail-client/)
- Plesk put a password-reset link beside each address (Apr 2025) and added Microsoft 365 Outlook instructions to its mail helper (Jul 2025). — [Plesk change log](https://docs.plesk.com/release-notes/obsidian/change-log/)

**DNS editing and propagation**
- Cloudflare rebuilt its DNS records page (opt-in 20 May 2026, default 30 Oct 2026): hideable columns, pinned rows, AND/OR filters, card layout on mobile, short explanations of proxy and TTL inside the form. Users asked for changing a record's type, which was missing at launch. — [Cloudflare DNS changelog](https://developers.cloudflare.com/changelog/product/dns/)
- It also warns when a record exists but will not be answered because the subdomain is delegated elsewhere (14 Sep 2026). — [same changelog](https://developers.cloudflare.com/changelog/product/dns/)
- Plesk added a "Troubleshoot DNS" link with a readable report (18.0.81, 15 Sep 2026). — [Plesk change log](https://docs.plesk.com/release-notes/obsidian/change-log/)
- Meridian keeps DNS on a tab inside each website's Manage page. Its guide says only that changes can take several hours, with no checking tool described there. — [cPanel docs](https://docs.cpanel.net/cpanel/meridian/websites/managing-dns-records/)
- Hostinger tells users to allow up to 24 hours. — [Hostinger help](https://www.hostinger.com/support/1583214-how-to-add-a-website-in-hostinger/)

**SSL failure**
- Forge's certificate card shows domains covered, status, issue and expiry dates, and why the last attempt failed (Nov 2025). It added manual renewal after a failure (Nov 2025), separated rate limits the user caused from the certificate service's own (Jan 2026), alerts when renewal is late (Apr 2026) and live DNS checks (Oct 2026). — [Forge changelog](https://laravel.com/forge/docs/changelog.md)
- Forge asks for one permanent CNAME so later renewals need no DNS work. — [Forge docs](https://laravel.com/forge/docs/sites/domains.md)
- Plesk shows a table of the DNS records a pending Let's Encrypt order needs (1 Sep 2026) and removed the email field from its form (26 Mar 2026). — [Plesk change log](https://docs.plesk.com/release-notes/obsidian/change-log/)
- cPanel Meridian lists affected domains in an Action Required panel with a Fix It button, but the AutoSSL error itself sits deeper: Domains table > Manage > Certificate Details > Automatic SSL. After fixing the cause, the user runs AutoSSL again. — [cPanel docs](https://docs.cpanel.net/cpanel/meridian/security/managing-ssl-certificates/)
- cPanel's classic SSL/TLS Status page shows the error and last run time beside each domain and has a "Has AutoSSL Problems" filter. — [cPanel docs](https://docs.cpanel.net/cpanel/security/ssl-tls-status/)
- Hostinger shows SSL status, with an install action, on the DNS page (Jul 2026). — [Hostinger 2026 updates](https://www.hostinger.com/blog/product-updates-2026)

**Backup restore**
- Plesk, selected objects: nine steps, one object type per run, so restoring a site, its database and its mail needs separate runs. Docs state existing objects are overwritten without a prompt. It can suspend the site during the restore. — [Plesk docs](https://docs.plesk.com/en-US/obsidian/customer-guide/advanced-backing-up-and-recovering-websites/restoring-backups.65200/)
- Hostinger, full WordPress restore: five steps with a checkbox acknowledging replacement of files and databases. It continues if the tab closes, and Restore History shows status, failure reason and Retry. It suggests, but does not make, a safety copy first. — [Hostinger help](https://www.hostinger.com/support/4283700-how-to-restore-a-website-backup-at-hostinger/)
- cPanel Meridian: the documented restore is a four-step archive extraction where the user pastes the archive path and a destination. Docs advise extracting to a separate folder because extracting into the home directory can overwrite live configuration. Databases, forwarders and filters are described as download-only. — [cPanel docs](https://docs.cpanel.net/cpanel/meridian/files/backing-up-and-restoring-account-data/)
- Enhance added single-file restore from backups (21 Jan 2026) and shows database size in the backup list (26 May 2026). — [Enhance release notes](https://enhance.com/support/release-notes)

**WordPress**
- Plesk's Smart Updates clones a site, tests the update on the clone, compares screenshots and holds back a failed update; it is a paid feature. [Snippet, partly an older article] — [Plesk KB](https://www.plesk.com/kb/docs/wp-toolkit-smart-updates/), [product page](https://www.plesk.com/wp-toolkit/smart-updates/)
- Only one restore point exists per WordPress site, and docs say it is not a backup. [Snippet] — [Plesk KB](https://www.plesk.com/kb/docs/wp-toolkit-restoring-a-wordpress-installation/)
- WP Toolkit renamed "Vulnerabilities" to "Security" (17 Dec 2026), and signs in to WordPress with a one-time link (14 Apr 2026). — [Plesk change log](https://docs.plesk.com/release-notes/obsidian/change-log/)

**Site errors**
- Meridian lists the 300 most recent web server errors, newest first, searchable and sortable, but the screen itself offers no suggested fix; the guide explains 404 and 500 errors separately. — [cPanel docs](https://docs.cpanel.net/cpanel/meridian/performance/diagnosing-site-errors/)

**Plan limits and upgrades**
- Meridian tells users near a limit to contact their host; no upgrade action is described. — [cPanel docs](https://docs.cpanel.net/cpanel/meridian/performance/checking-traffic-and-resource-usage/)
- Hostinger's usage page draws the plan limit as a red line on each graph, separates brief limit hits ("faults") from sustained use, lists the largest folders and processes per website, and refreshes every 10–15 minutes. — [Hostinger help](https://www.hostinger.com/support/2436138-how-to-check-resource-usage-in-hostinger/)
- Enhance lets customers see each website's usage history against limits (22 Nov 2026) and warns admins who set I/O limits too low (12 Nov 2025). — [Enhance release notes](https://enhance.com/support/release-notes)

### Inferences
- Showing the largest folders beside the limit gives the customer a way to fix the problem before being asked to pay.
- A restore that lets the user tick site, database and mail together, makes its own safety copy first, and reports progress would beat Plesk, Hostinger and cPanel as documented. This is the clearest opening for a new panel.
- Client setup details belong on the mailbox itself. Routing through Webmail, as Meridian does, adds steps.

### Gaps
- Meridian's DNS guide does not describe its add-record form or validation, so that screen could not be compared.
- Step counts come from documentation, not from timed use.

## 5. How do multi-role products separate roles and show impersonation?

### Takeaway
Three models exist: separate products (WHM and cPanel), a level switch (DirectAdmin), and one panel filtered by role (Enhance, CloudPanel). For impersonation, Enhance's permanent coloured banner with a return button is the best-documented pattern.

### Cited Findings
- Enhance states that admins and users share one login and see only relevant tools. [Vendor claim] — [Enhance features](https://enhance.com/product/features)
- During impersonation Enhance shows a yellow banner and a Return to Admin button at top right. — [hosting.com KB](https://kb.hosting.com/docs/from-cpanel-to-enhance-everything-you-need-to-know)
- Enhance had to fix impersonation being lost on a hard refresh (22 Jan 2026). — [Enhance release notes](https://enhance.com/support/release-notes)
- cPanel had an endless two-factor prompt when opening a customer account from WHM with root 2FA on, fixed 27 Jul 2026. — [cPanel 138 changelog](https://docs.cpanel.net/changelogs/138-change-log/)
- Plesk warns administrators when they use the AI assistant while acting as another role (27 Oct 2026). — [Plesk change log](https://docs.plesk.com/release-notes/obsidian/change-log/)
- Plesk: Customers > pick customer > Log In as Customer; a similar link exists for resellers. Service Provider view is for selling hosting; Power User view has no plan, reseller or customer tools and is unavailable once a customer or reseller exists. [Snippet] — [Plesk admin guide](https://docs.plesk.com/en-US/obsidian/administrator-guide/70562/)
- DirectAdmin: "Login as" opens the account, and the way back is Logout under the username, which gives no lasting sign of whose account is open. [Snippet, third-party guides] — [Akamai guide](https://www.akamai.com/cloud/guides/creating-accounts-on-directadmin/), [ipServerOne KB](https://kb.ipserverone.com/?p=16443)
- DirectAdmin: an admin using "Login as" on a restricted user complained of losing the full menu while helping them. [Snippet] — [DirectAdmin forum](https://forum.directadmin.com/threads/restrict-user-view-function.72954)
- CloudPanel has three roles: Admin; Site Manager (all sites, no admin area); User (assigned sites only). Its page does not mention impersonation. — [CloudPanel docs](https://www.cloudpanel.io/docs/v2/admin-area/users/)
- Forge hides settings that Viewers cannot edit (Nov 2025), and shows mandatory permissions as visible but locked when editing roles (Mar 2026). — [Forge changelog](https://laravel.com/forge/docs/changelog.md)

### Inferences
- Impersonation needs three things: a banner on every page naming the account, a one-click return, and log entries that name both the operator and the customer. The third is my recommendation; no source documented it well.
- Hide what a role can never use. Where a plan, not a role, blocks a feature, say so instead of hiding it.

### Gaps
- No screenshots of WHM or Plesk impersonation were available to compare.
- No research was found on how often operators act in the wrong account.

## 6. Which features now count as expected?

### Takeaway
Command palette, dark theme, guided setup, two-factor and an activity log are now baseline. Passkeys and AI help are arriving now. Accessibility and usable mobile layouts have become explicit release work.

### Cited Findings

| Feature | Status late 2026 | Evidence |
|---|---|---|
| Command palette | Expected | Forge, Meridian, Railway, Render (section 2) |
| Dark theme | Expected | Most requested cosmetic change in [cPanel's survey](https://www.cpanel.net/blog/announcements/cpanel-whm-2025-survey-results); in [Meridian](https://www.cpanel.net/blog/products/meridian-a-new-cpanel-user-experience/); [Hostinger, Jul 2026](https://www.hostinger.com/blog/product-updates-2026); DigitalOcean, 29 Jun 2026 [Snippet] ([release notes](https://docs.digitalocean.com/release-notes/recent/)); Enhance since May 2023 ([notes](https://enhance.com/support/release-notes)) |
| Guided setup | Expected for customers | Meridian, Hostinger (section 4); Plesk's Node.js deployment wizard, 8 Dec 2026, which can be skipped ([change log](https://docs.plesk.com/release-notes/obsidian/change-log/)) |
| Two-factor | Expected | Plesk can enforce it ([change log](https://docs.plesk.com/release-notes/obsidian/change-log/)); Enhance shows each user's status ([notes](https://enhance.com/support/release-notes)) |
| Passkeys | Emerging | Plesk Passkeys extension, 8 Dec 2026 ([change log](https://docs.plesk.com/release-notes/obsidian/change-log/)). cPanel: a third-party blog claims support [Snippet] ([MassiveGrid](https://massivegrid.com/blog/cpanel-2026-new-features-updates)), but the [138 changelog](https://docs.cpanel.net/changelogs/138-change-log/) does not mention it. Treat as unconfirmed |
| Activity log | Expected | Plesk now logs backup, restore and import (27 Oct 2026, [change log](https://docs.plesk.com/release-notes/obsidian/change-log/)); Forge exposes organisation and server feeds ([changelog](https://laravel.com/forge/docs/changelog.md)); Vercel includes one on every plan, showing who, what and when ([docs](https://vercel.com/docs/activity-log)) |
| AI help | Becoming common, contested | Plesk assistant for resellers and customers, with administrator approval of each action (27 Oct 2026) and an "Ask AI" button on failed tasks (8 Dec 2026) ([change log](https://docs.plesk.com/release-notes/obsidian/change-log/)); Hostinger says its agent handles about 83% of support contacts [Vendor claim] ([updates](https://www.hostinger.com/blog/product-updates-2026)) |
| Mobile | Expected to work | Vercel bottom bar, Cloudflare card layout, Forge mobile pass (Oct 2025) and responsive pass (Apr 2026) (section 2) |
| Accessibility | Expected, partly by law in the EU | Plesk's 200-page overhaul (section 1); Forge contrast, labels, arrow keys and Esc (Nov–Dec 2025, [changelog](https://laravel.com/forge/docs/changelog.md)) |

- Plesk removed the AI entry from its search bar and kept one chat button (15 Sep 2026), which suggests mixing search and chat did not work well. The log gives no reason. — [Plesk change log](https://docs.plesk.com/release-notes/obsidian/change-log/)

### Inferences
- "Ask AI" on a failed task is better placed than a general chat home page, because the context is already there. A plain-language cause and next step must exist first; AI should not be the only explanation.
- Administrator approval before AI changes anything suits a multi-tenant server.

### Gaps
- No independent data on how much customers use AI help, passkeys or mobile in hosting panels.

## 7. Which patterns should a new multi-role panel adopt or avoid?

### Takeaway
Adopt goal-based areas, a state-first site page, failure reasons beside the fix, and visible impersonation. Avoid burying daily tasks, silent overwrites and forced promotion.

### Cited Findings

**Adopt**

| # | Pattern | Why it helps | Evidence of effect |
|---|---|---|---|
| 1 | Five to seven goal-based areas, account and billing in the profile menu | Fewer places to look | Convergence across [cPanel](https://www.cpanel.net/blog/products/meridian-a-new-cpanel-user-experience/), [Hostinger](https://www.hostinger.com/changelog/hpanel-sidebar-navigation-reorganized-into-grouped-sections), [Forge](https://laravel.com/blog/everything-you-need-to-know-about-the-new-forge-laravel-vps). No measured results |
| 2 | Home that starts with what needs action | Turns a menu into a to-do list | [Meridian docs](https://docs.cpanel.net/cpanel/meridian/getting-started/welcome-to-meridian/). No measured results |
| 3 | Command palette over pages, records and actions | Restores one-step access for experts | Wide adoption; no usage data |
| 4 | Failure reason and retry on the certificate, restore or deployment itself | Cuts guesswork | [Forge](https://laravel.com/forge/docs/changelog.md), [Hostinger restore](https://www.hostinger.com/support/4283700-how-to-restore-a-website-backup-at-hostinger/). Reviewers complain of vague errors ([AWS reviews](https://aws.amazon.com/marketplace/reviews/reviews-list/B01N9MOK9H?page=8)) |
| 5 | Site live on a temporary address, DNS later | Removes the main setup block | [Hostinger](https://www.hostinger.com/support/1583214-how-to-add-a-website-in-hostinger/), [Forge](https://laravel.com/forge/docs/sites/domains.md). No measured results |
| 6 | DNS check that compares expected and actual records | Replaces "wait 24 hours" | [Plesk](https://docs.plesk.com/release-notes/obsidian/change-log/), [Cloudflare](https://developers.cloudflare.com/changelog/product/dns/). No measured results |
| 7 | Impersonation banner with one-click return | Prevents changes in the wrong account | [hosting.com KB](https://kb.hosting.com/docs/from-cpanel-to-enhance-everything-you-need-to-know). No measured results |
| 8 | Warn near a limit (75–90%), name whose limit it is, show what is using it | Lets people act before failure | [Meridian: 75% and 90%](https://docs.cpanel.net/cpanel/meridian/performance/checking-traffic-and-resource-usage/), [Cloudflare: 85%](https://developers.cloudflare.com/changelog/product/dns/), [Hostinger](https://www.hostinger.com/support/2436138-how-to-check-resource-usage-in-hostinger/). No measured results |

**Avoid**

| # | Pattern | Why it hurts | Evidence |
|---|---|---|---|
| 9 | Burying daily tasks (mail, databases, PHP) under extra tabs, or showing actions only on hover | Slows operators | Strongest user evidence: the [Plesk thread](https://talk.plesk.com/threads/active-list-will-be-discontinued-and-replaced-by-dynamic-list-starting-march-2024.370757/) and an [issue Plesk classed as Critical](https://talk.plesk.com/threads/how-to-click-from-classic-list-into-active-view-instead-of-dynamic-view.362047/) |
| 10 | Restores that overwrite without asking, or need one run per object type | Data loss, incomplete restores | [Plesk docs](https://docs.plesk.com/en-US/obsidian/customer-guide/advanced-backing-up-and-recovering-websites/restoring-backups.65200/) |
| 11 | Small faint text and forced short pages in long lists | Hard to scan | [Coolify issue](https://github.com/coollabsio/coolify/issues/11195), fixed with a page-size setting |
| 12 | Promotions or an AI chat as the home page | Pushes status down | [Hostinger changelog](https://www.hostinger.com/changelog/new-ai-powered-home-with-product-discovery); user harm not proven |
| 13 | Two parallel interfaces | Doubles build and test cost | [Plesk staff](https://talk.plesk.com/threads/active-list-will-be-discontinued-and-replaced-by-dynamic-list-starting-march-2024.370757/) |

### Inferences
- A sensible target from the click complaints: mail, databases, PHP, files, SSL and backups reachable in one click from a site's page, and two from the site list. This number is my recommendation, not a published standard.
- If the panel is redesigned again later, redirect old addresses and let search find old names, as Forge and Cloudflare did.

### Gaps
- Almost every "why it helps" here is reasoned from vendor practice and user complaints. A direct search for usability studies with task-completion data on hosting panels found only vendor and host opinion pieces.
