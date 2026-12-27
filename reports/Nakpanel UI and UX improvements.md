# Fix Nakpanel's defects before restructuring it

Nakpanel does not need a new look. Its shell, colours, dark theme and in-panel navigation are sound, and an automated accessibility scan of 141 page renders found no text contrast failures. The trouble is inside the pages. A few screens mislead people or remove things without warning, shared parts such as dialogs and messages have unsafe defaults, and the domain page shows 19 tools through as many as seven overlapping menus. Fix the defects first, because most are small. Then repair the shared parts and speed, and only then restructure the domain workspace and Home. Keep mail, files and databases one click away throughout: burying daily jobs drew the strongest user complaint found about any competitor's redesign ([Plesk forum](https://talk.plesk.com/threads/active-list-will-be-discontinued-and-replaced-by-dynamic-list-starting-march-2024.370757/)). Nothing here was tested with real users, so try the new structure on a few people before you build all of it.

**If you do only six things, do these, in this order:**

1. Stop "Apply add-ons" from removing add-ons that are not ticked (item 1).
2. Make failed sign-ins look like failures and stay on the sign-in page (item 2).
3. Stop the sidebar saying "All services healthy" when the check failed, and fix the links that lead nowhere useful (items 3 and 4).
4. Centre the dialogs and repair the two broken layouts (item 6).
5. Compress and cache the panel's files. In a simulated slow 4G test, compression alone cut the wait for the dashboard's first content from 5.3 to 1.2 seconds (item 14).
6. Give the domain page one menu, and give each role a Home that says what to do next (items 16 to 18).

## The ranked list: 27 changes in six phases

The numbers are one overall ranking, and each phase can ship separately. Impact and effort are my relative estimates. Code paths are under `internal/control/` unless they start with `output/` or `docs/`. "Confirmed defect" means the cause was read in the code. It does not mean it was reproduced on a running panel.

| Phase | Items | Depends on |
|---|---|---|
| 1. Defects that mislead, or lose data or access | 1–8 | Nothing |
| 2. Shared fixes with wide effect | 9–13 | Nothing. Do item 9 before any wider style work |
| 3. Speed | 14–15 | Nothing. Item 15 is easier after item 2 |
| 4. Main journeys | 16–21 | Item 13 (names) before 16. Items 3 and 19 feed 17 |
| 5. Lists at scale | 22–25 | Item 13 before 25. Item 22 can ship at any time |
| 6. Consistency and code structure | 26–27 | Item 9. Loading only each page's own code needs the file split in 26 |

### Phase 1: Defects that mislead people, or lose data or access

**1. Applying one add-on can remove the others.** The checkboxes never show what a subscription already has. Tick one new add-on, press Apply, and every unticked one is deleted under the message "Add-on plans updated." Tick the current add-ons in advance, list what will be added and removed, and confirm removals.

*Affects administrators, resellers and their customers. Impact: high. Effort: small. Basis: confirmed defect. Evidence: `web/workspace.templ:3055-3065`, `quota/provider.go:1568-1580`.*

**2. Failed sign-ins look like success, or lead away from the form.** A rejected two-factor code appears in a green success box. A wrong password opens a separate error page. Too many wrong codes send people back to sign-in with no reason. Make the default message style neutral and use the failure style here, which also corrects four other failure messages. Show a wrong password on the form with the email kept, and explain lockouts. Keep the wording general, so it does not reveal which accounts exist ([OWASP](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html)).

*Affects everyone. Impact: high. Effort: small for the colour, medium for the form. Basis: confirmed defect. Evidence: `web/pages.templ:3,63`, `web/assets/input.css:4209-4220`, `http/login_security.go:531-536,678-686`.*

**3. The panel can say all is well when it does not know.** If the status check fails, the sidebar can still read "All services healthy". On Home, the "Needs attention" number counts only open issues, so it can show 0 above a list of problems. Add an "Unknown" state, count what is listed, and tell customers only about their own websites.

*Affects everyone. Impact: high. Effort: small. Basis: confirmed defect. Evidence: `web/attention.go:304-313`, `web/helpers.go:3282-3308`, `web/workspace.templ:615`.*

**4. Several links do not lead where they say.** For administrators and resellers, mail links open the website list. A database found by search opens a page with no actions. A new customer who follows "Review hosting resources" gets a permission error. Send database results to that website's Databases tab, relabel the mail links "Choose a website to manage mail", and send customers to their subscriptions. Remove the create form on the global Databases page too. It appears to generate a password that nobody is shown, though that is an inference from a code search.

*Affects all roles. Impact: high. Effort: small. Basis: confirmed defect, except the password point. Evidence: `http/mail_workspace.go:30-45`, `workspace/store.go:324`, `web/site_create.templ:37`, `web/database_workspace.templ:78-84`.*

**5. Resetting DNS can end in a technical error page.** If the person has not recently confirmed their password, they see "Precondition Required". The step that prevents it is a separate item in an overflow menu. Ask for the password inside the reset dialog, then continue.

*Affects all roles. Impact: high. Effort: medium. Basis: confirmed defect. Evidence: `http/dns_template.go:338-340`, `web/workspace.templ:2159`.*

**6. Three layouts are visibly broken.** Most dialogs open in the top-left corner. On the server backups page at desktop width, the rotation text wraps to about one letter per line. On phones, the plan editor's six tabs overlap and cannot be read. Restore dialog centring in the shared style, make the backup sections normal blocks, and use the scrolling tab strip the design guide already requires.

*Affects everyone for dialogs, administrators and resellers for the rest. Impact: high. Effort: small. Basis: confirmed defect; dialog position was measured in local previews, the other two in live screenshots. Evidence: `web/assets/input.css:3361,8476`, `output/flow-audit/rotation/live-rotation-1440-light.png`, `output/unified/live-service-plans-new-tab=services-390.png`.*

**7. Some screens show wrong or empty information.** The subscription Activity tab is always empty for customers and resellers. "Recent websites" shows an administrator's six oldest. The search and filters on reseller plans do nothing. Load activity by subscription and role, sort by newest, and apply the filter.

*Affects all roles. Impact: medium. Effort: medium. Basis: confirmed defect. Evidence: `workspace/store.go:377-379`, `web/attention.go` (`recentSites`), `web/workspace.templ:4018-4026,4120`.*

**8. Suspending a customer is described in two ways.** One dialog mentions only panel access. The bulk dialog says their hosted websites are suspended too. Which is true was not traced. Find out, then state the real effect and the number of websites in both.

*Affects administrators, resellers and their customers. Impact: high if websites do go offline. Effort: small. Basis: confirmed inconsistency. Evidence: `web/workspace.templ:2492,2510`.*

### Phase 2: Shared fixes that improve many screens at once

**9. Small layout faults make good pages look unfinished.** Icons touch their labels and text runs into card edges. Underneath, 76 style rules sit outside the layer system and override everything, so 62 text-size rules can never take effect. Move those rules into the base layer first, then set safe spacing for buttons and cards once. Text sizes will shift on many pages, so compare screenshots before and after.

*Affects everyone, and whoever maintains the styles. Impact: medium. Effort: medium. Basis: measured in code and local previews. Evidence: `web/assets/input.css:24-62`, `output/flow-audit/rotation/live-manager-1440-light.png`.*

**10. Keyboard focus disappears behind the top bar.** In a test of 11 pages, 26 of 169 stops were fully hidden at phone width and 6 of 195 on desktop. The skip link lands under the bar too. Set one scroll offset from the bar's height and delete the scattered ones.

*Affects keyboard users. Impact: medium. Effort: small. Basis: published standard ([W3C, Focus Not Obscured](https://www.w3.org/WAI/WCAG22/Understanding/focus-not-obscured-minimum.html)). Evidence: `web/workspace.templ:54`, `web/assets/input.css:3657-3670`.*

**11. Form errors do not point to the field.** Most failures return one notice at the top of the page, and people must work out which field it means. Return the field name with the error, show the message beside that field and keep what was typed. Placing errors beside the field cut completion time in tested research ([Google Research](https://research.google/blog/simple-is-better-making-your-web-forms-easy-to-use-pays-off/)), and [GOV.UK](https://design-system.service.gov.uk/patterns/validation/) recommends keeping values. Start with website, mailbox, database and customer forms.

*Affects everyone, screen-reader users most. Impact: high. Effort: large. Basis: tested research and published guidance. Evidence: `http/server.go:3952-3971`; a working pattern exists at `web/static/app.js:4381-4430`.*

**12. Phone and tablet controls are only partly finished.** Your guide asks for 44px targets on phones, but 33 of 43 controls on the Mail page were under 40px. The top bar takes 113px of an 844px screen. On tablets the Subscriptions page scrolls sideways because a closed panel still takes up space. Replace the scattered sizes with one shared rule, drop the repeated page title from the phone bar, and hide the closed panel. The 44px figure is your own rule. The published minimum is 24px ([W3C](https://www.w3.org/WAI/WCAG22/Understanding/target-size-minimum.html)), and only one control was found below it.

*Affects phone and tablet users. Impact: medium. Effort: small. Basis: your design guide; confirmed defect for the sideways scroll. Evidence: `docs/UI_UX_DESIGN_SYSTEM.md` section 4, `web/assets/input.css:5144-5159`.*

**13. One tool has several names.** The nginx page alone is "Hosting", "Hosting settings" and "Hosting & nginx". Store one name per tool and use it in tabs, headings, search and messages. The word list below is the starting point.

*Affects everyone. Impact: medium. Effort: medium. Basis: confirmed inconsistency. Evidence: `web/workspace.templ:1644`, `web/domain_workspace.templ:125`, `web/static/command-palette.js:5-6`.*

### Phase 3: Speed

**14. Every full page load downloads everything again.** The panel sends about 1.40 MB of files uncompressed and gives browsers no caching instructions. Moving around inside the panel avoids this, but signing in, refreshing or opening a new tab does not. With gzip it would be about 0.58 MB. Compress the files at build time, put a content code in each file name and let browsers keep them. Do not compress the pages themselves until someone has checked the security risk, because they carry a security token.

| Simulated slow 4G phone | First content today | With gzip only |
|---|---|---|
| Sign-in | 3.34 s | 0.75 s |
| Administrator dashboard | 5.34 s | 1.15 s |

*Affects everyone, slow or metered connections most. Impact: high. Effort: medium. Basis: measured locally. Evidence: `web/assets.go:19-141`.*

**15. The sign-in page loads the whole application.** It downloads about 980 KB for two fields and runs 4% of the script it fetches. The font alone is 352 KB. Give sign-in its own small files, cut the font to the characters and weights you use, and load it early. While there, add the server's name, a show-password control and help for a forgotten password. NIST recommends the show-password option ([SP 800-63B-4](https://pages.nist.gov/800-63-4/sp800-63b.html)).

*Affects everyone. Impact: medium. Effort: medium. Basis: measured locally, plus a published standard. Evidence: `web/pages.templ:3-40`, `web/assets/input.css:1-7`.*

### Phase 4: Main journeys

**16. The domain page shows its menu more than its content.** The header, status strip and tabs take about 367px of a 900px screen. On a phone, content starts about 590px down. Eleven tools hide under "More", including Backups and Logs, and restoring from there takes six clicks. Two different pages are both called Hosting. Use the structure in the next section, merge the Hosting pages, and make "Open website" a secondary button.

*Affects all roles daily. Impact: high. Effort: large. Basis: measured in local previews; the grouping is judgement informed by user complaints. Evidence: `web/workspace.templ:1640-1672,811-836,1022-1069`, `output/phase9-recheck/live-390-_sites_1_logs.png`.*

**17. Home does not say what to do next.** Two primary buttons compete, limits appear twice, and customers read a line about server health that is not for them. Use one order per role, as set out below.

*Affects all roles. Impact: high. Effort: medium. Basis: confirmed in code; the order is judgement and industry practice. Evidence: `web/workspace.templ:505-663`, `output/hosted-2026-12-18/ux-flow/after-5-1440.png`.*

**18. A new install or a new customer gets no first step.** With no websites, Home sends people to a subscriptions page that is also empty on a new server. Show a short checklist that reads real account state, ticks itself off and disappears when done. Prefer this to a tour. In one 70-person test of phone apps, tutorials brought no gain and made tasks feel harder ([NN/g](https://www.nngroup.com/articles/mobile-tutorials/)).

*Affects new administrators and customers. Impact: high. Effort: medium. Basis: judgement; the gap is confirmed by search. Evidence: `web/workspace.templ:690-693`.*

**19. Limit messages tell customers to do things they cannot do.** A customer at the domain limit is told to raise it, then learns only the provider can. Home's capacity panel ignores disk, traffic and mailboxes. A reseller sees plan maximums but not what is used or left to sell. Say what is used, what can be removed and who can raise the limit ([HashiCorp Helios](https://helios.hashicorp.design/patterns/disabled-patterns)). Warn early: the bandwidth bar in cPanel's new theme changes colour at 75% and 90% ([cPanel](https://docs.cpanel.net/cpanel/meridian/performance/checking-traffic-and-resource-usage/)). Those percentages are convention, not evidence.

*Affects customers and resellers. Impact: high. Effort: medium. Basis: confirmed defect for the wording, industry practice for warnings. Evidence: `web/workspace.templ:2985,3102,4225-4234`, `web/attention.go:397-400`.*

**20. Restore recommends a safety copy but does not make one.** One dialog mentions it and two do not. Add a ticked "Back up the current site first" option to all three, name exactly what will be overwritten, and show progress, the failure reason and a retry in one place. Competitors are weak here. Plesk overwrites existing objects without asking ([Plesk](https://docs.plesk.com/en-US/obsidian/customer-guide/advanced-backing-up-and-recovering-websites/restoring-backups.65200/)), and Hostinger suggests a safety copy without making one ([Hostinger](https://www.hostinger.com/support/4283700-how-to-restore-a-website-backup-at-hostinger/)). I infer this is your best chance to be clearly better.

*Affects all roles. Impact: high. Effort: medium. Basis: industry practice and judgement. Evidence: `web/workspace.templ:2435`, `web/backup_manager.templ:155`, `web/helpers.go:2994-3001`.*

**21. Failures are easy to find but hard to act on.** Raw system errors appear as the main message, every refusal uses the same sentence, and no retry was found in the task or issue lists. Lead with a plain cause and next step, put raw output under "Technical details", and add "Retry" or "Open and retry" to the failed task.

*Affects all roles. Impact: medium. Effort: medium. Basis: industry practice ([Cloudscape](https://cloudscape.design/patterns/general/errors/error-messages/)). Evidence: `web/attention.go:94-113`, `http/error_ui.go:276-277`, `web/operations.templ:76-109`.*

### Phase 5: Lists that still work with hundreds of customers

**22. A customer's details cannot be corrected.** There is no way to fix an email, company or note, and no route to delete a customer or subscription was found. Add editing first. Add deletion later, with the same preview of what goes and what stays that website removal already has.

*Affects administrators and resellers. Impact: high. Effort: medium. Basis: confirmed gap. Evidence: `web/workspace.templ:2505`, `http/server.go:416-419,491`.*

**23. The customer and reseller lists cannot be searched.** They have no search, filter, sort or paging. Reuse the list controller that Websites and Backups already have, then add plan and status filters to Subscriptions. After that, add filter addresses people can share, CSV export and bulk website actions.

*Affects administrators and resellers. Impact: high as accounts grow. Effort: medium. Basis: confirmed gap. Evidence: `web/workspace.templ:2478-2497,4127-4164`; existing controller at `web/domain_inventory.templ:29`.*

**24. Rows show everything, so problems do not stand out.** Three website cards carry 18 buttons, a page of eight websites has 91 keyboard stops, and a subscription at 5 of 5 domains looks like one at 1 of 5. Use two-line rows, show only what is unusual, and turn usage amber near its limit. Show Files, Databases and Mail on each website and put the rest in a row menu. Make global Mail a list of domains instead of opening every domain in full.

*Affects administrators and resellers most. Impact: medium. Effort: medium. Basis: measured in local previews; the row design is judgement. Evidence: `web/domain_inventory.templ:104-126`, `output/hosted-2026-12-18/ux-flow/after-0-390.png`.*

**25. Search can hide the customer you typed.** All result types share eight places and websites come first, so eight matching websites push out the matching customer. Limit results per type and group them. Add resellers, plans, company names, page links and the missing create actions. Treat search as a shortcut, never as the only route.

*Affects administrators and resellers. Impact: medium. Effort: small. Basis: confirmed in code. Evidence: `workspace/store.go:320-346`, `web/static/command-palette.js:87-177`.*

### Phase 6: Consistency and code structure

**26. The same part is built many ways.** There are two button systems, six message styles, 23 empty-state styles and at least ten header patterns. Agree one of each, starting with the guide's own `.np-btn`, which templates use 18 times against 276 for the older secondary button. Delete duplicates such as the second "add website" form and the global DNS page, once the server issue that links to it points elsewhere. Then split `workspace.templ` (4,751 lines) and `app.js` (6,046 lines) by area, so each page loads only its own code. Add build checks for text size, unused styles and file size.

*Affects maintainers directly and users through drift. Impact: medium. Effort: large. Basis: measured in code. Evidence: `web/workspace.templ`, `web/static/app.js`, `web/design_system_test.go`.*

**27. Dates, sizes and prices are not consistent.** One event can show UTC on one screen and local time on another, with no zone on either. Plan prices always use a dollar sign, and the editor asks for cents. Use one date format with the zone shown, one size format, a currency setting and a normal price field.

*Affects everyone, most of all outside the US. Impact: medium. Effort: medium. Basis: confirmed in code. Evidence: `web/helpers.go:2441-2499,3325-3330`, `web/workspace.templ:4320`.*

## Target structure: daily jobs stay in sight

### Domain workspace

Use one bar in the same order for every website and role. Two changes matter: Backups and Logs come out of "More", and Hosting goes in. Hosting is mostly nginx settings, and its everyday facts (status and HTTPS) belong on Overview. I found no usage data, so test that swap first.

The 19 tools are those in today's tab list (`web/workspace.templ:1640-1672`).

| Place | Tools |
|---|---|
| Always visible (9) | Overview, Files, Databases, Mail, PHP, DNS, SSL/TLS, Backups, Logs |
| More: Website settings (4) | Hosting settings, FTP & SFTP, Scheduled tasks, Statistics |
| More: Apps and code (4) | WordPress Toolkit, Applications, Git, Staging |
| More: Performance and API (2) | Valkey cache, API & webhooks |

Keep the label "More" when a tool inside it is open, and mark that tool as current. Today the label changes to the tool's name, which hides its neighbours. Overview should stop repeating the menu. It should show status, the last problem with its fix, usage and the next step, plus an "Open WordPress Toolkit" button on WordPress sites. Files should keep the domain header instead of replacing it. The Domain tools dialog can remain as the phone menu, with the same groups and names.

| Role | What differs inside the same bar |
|---|---|
| Customer | Plain status words. If the plan blocks a tool, say so and say who can change it |
| Reseller | Adds links to the customer, the subscription and "Change plan" |
| Administrator | As reseller, plus open technical details and links to server settings |
| Support View | Exactly what the customer sees, with the banner and exit. Fix one link that leaves this view (`web/mail_workspace.templ:73`) and one that only returns to Home (`web/helpers.go:2407-2414`) |

Hide a tool only when the role can never use it.

### Home

The order below follows one rule: problems first, then limits, then work in progress, then shortcuts. cPanel's new theme also leads with an "Action Required" list ([cPanel](https://docs.cpanel.net/cpanel/meridian/getting-started/navigating-meridian/)). No vendor has published results for this layout.

| Order | Administrator | Reseller | Customer and Support View |
|---|---|---|---|
| Main button | Add customer, with hosting in the same form | Same | Add website |
| First, until done | Create a plan, add a customer, set nameservers, configure mail, set a backup destination | Create a plan, add a customer, add a website | Add a website, point DNS, turn on SSL, create a mailbox |
| 1. Needs attention | Server, website, certificate and limit problems | Same, for their own customers | Same, for their own websites |
| 2. Capacity | Live server health | Used, committed and left to sell | Disk, traffic, mailboxes and databases against the plan |
| 3. Work | Running and failed jobs | Same | Same |
| 4. Websites | Newest, with Files, Databases, Mail and DNS links | Same | Their websites, with the same links |

Remove the buttons that repeat the sidebar and the second capacity panel, and turn the four plain counts into links.

### Where the design guide itself must change

- **Section 3.2, menus.** Add Databases to the customer sidebar, once the global Databases list has working row actions. Remove the reseller "Tools & Utilities" page, which mostly repeats the sidebar. Account security is already in the footer. Rename "Websites & Domains" to "Websites" if you accept the word list.
- **Section 4, components.** Record dialog centring, the neutral message default, and one date format.
- **Section 4, tables.** The guide turns every table into stacked cards on phones. Allow a scrolling table where people compare numbers.

Everything else fits the current guide.

## Better words for confusing labels

| Today | Use instead | Where |
|---|---|---|
| Issue with ACME | Get free SSL certificate | `web/certificate_lifecycle.templ:71-72` |
| Save & reconcile | Save changes | `web/workspace.templ:1063-1064` |
| Convergence | Status | `web/workspace.templ:1027` |
| Configuration has not converged / Reconcile | Your latest settings were not applied / Review settings | `web/attention.go:106-113` |
| Initialize DNS to instantiate the current global template | Create the standard DNS records for this domain | `web/workspace.templ:2308` |
| Enable Stalwart mail service | Turn on email for this domain | `web/mail_workspace.templ:145` |
| No system account has converged for this subscription yet | Your hosting account is still being set up | `web/workspace.templ:3146` |
| Precondition Required | Confirm your password to continue | `http/error_ui.go:292-298` |
| The domain limit is reached. Raise it on the plan… (to customers) | You have used 5 of 5 domains. Remove one or ask your provider to upgrade | `web/workspace.templ:3102` |
| Hosting, Hosting settings, Hosting & nginx | Hosting settings | `web/domain_workspace.templ:125` |
| PHP applications (also hosts Node.js and Python) | Applications | `web/workspace.templ:1668` |
| FTP / SFTP access, Access, Account Access | FTP & SFTP | `web/domain_workspace.templ:136` |
| Subscriber | Customer | `web/workspace.templ:2594` |
| Reference price, cents | Monthly price, in your currency | `web/workspace.templ:4320` |

Use "website" for something you host and "domain" for the name and its DNS.

## What already works and should stay

- The single shell, brand tokens, both themes, and the Support View banner with its exit.
- In-panel navigation, with its progress bar, restored scroll position, retry and unsaved-changes guard.
- Keyboard focus in dialogs, passkeys and password-manager support.
- The activity centre: issues, tasks, history and inbox in one place.
- Command search, including jumps such as "example.com php".
- The Tools & Settings directory, Managed Services, PHP runtimes, Backups and site-level Databases pages.
- Website creation with live progress, "Add subscription" with its summary, and website removal that shows what is kept.
- Restoring a single missing file from a backup.
- The domain switcher, which keeps you on the same tool.

## Popular advice to ignore

- **"Everything within three clicks."** NN/g found no published data behind the rule ([NN/g](https://www.nngroup.com/articles/3-click-rule/)). Let rare jobs sit deeper.
- **"Hide more to look cleaner."** In 2023 and 2024, Plesk users objected when functions moved into sub-menus. In 2021, a Plesk administrator classed an extra click to reach the mailbox list as Critical ([Plesk forum](https://talk.plesk.com/threads/how-to-click-from-classic-list-into-active-view-instead-of-dynamic-view.362047/)).
- **"Confirm every action."** People stop noticing repeated warnings ([Vance et al.](https://aisel.aisnet.org/misq/vol42/iss2/3)). Keep strong checks for data loss only.
- **"Offer simple and advanced versions."** Plesk dropped its second view because two views doubled development and testing ([Plesk forum](https://talk.plesk.com/threads/active-list-will-be-discontinued-and-replaced-by-dynamic-list-starting-march-2024.370757/)).
- **"Put an AI chat on Home."** Hostinger did ([changelog](https://www.hostinger.com/changelog/new-ai-powered-home-with-product-discovery)) and published no results.
- **"Turn every table into cards on phones."** No comparison supports it, and WCAG exempts data tables from its narrow-screen rule ([W3C](https://www.w3.org/WAI/WCAG22/Understanding/reflow.html)).
- **"Always validate while typing."** [GOV.UK](https://design-system.service.gov.uk/patterns/validation/) says to check on submit, while [one small 2009 test](https://alistapart.com/article/inline-validation-in-web-forms/) favoured checking as people leave a field. Both approaches avoid showing an error before someone has finished typing.

## How to tell whether it worked

Take a baseline before phase 4, then repeat it after phases 4 and 5. Ask about five people for each role to do the same tasks without help:

1. Add a website and get a working certificate.
2. Create a mailbox and find its connection details.
3. Find a database's connection details.
4. Work out why a website is down.
5. Restore yesterday's backup safely.
6. Say what to do when a limit is reached.
7. For providers, find a customer and change their plan.

Record who finished, how long it took and where they went wrong. Report roles separately. Groups this small reveal problems but do not prove percentages. To compare two versions of the domain menu as plain text lists, NN/g advises 50 or more people per version ([NN/g](https://nngroup.com/articles/interpreting-tree-test-results/)). A smaller group gives direction only.

Track four product measures as well:

- Time from first sign-in to a working website with a certificate.
- Share of failed jobs that succeed on retry.
- Support requests by topic.
- The page load time that three in four visits beat. Google's threshold for main content is 2.5 seconds ([web.dev](https://web.dev/articles/vitals)).

Nakpanel runs on other people's servers, so keep any measurement local and opt-in.

## What this research cannot tell you

- **No one used the panel.** No real user, screen reader or physical phone was tested. Findings come from code at commit 7820388, saved screenshots and local previews with sample data. Click counts come from the templates.
- **Timings are simulated** on a local server over HTTP/1.1, not the live setup. Trust the gap between before and after more than the exact seconds.
- **Accessibility checks were partial.** Automated tools find only part of the problems, and pages needing live data were checked in loading or error states.
- **Some claims rest on searches.** "No export", "no retry in the task list" and "no first-run guide" mean none was found.
- **Established while building:** suspending a customer takes their websites, email, FTP and scheduled tasks offline and blocks their sign-in. Nothing is deleted.
- **Not established:** whether provider contact details are already stored, and whether one restore can already cover files, database and mail together.
- **Complaints are skewed.** Reddit, G2 and Capterra could not be read, so they come from vendor forums, reviews and surveys. People who object post more often.
- **Structural evidence is thin.** No vendor published measured results for a redesign. No controlled study was found on site-first navigation, command search, checklists or limit messages.
- **Sources.** Every outside link in this report was opened during the research, though only the abstract of Vance et al. was read. Sources seen only as search summaries were left out.

The phase 1 defects do not depend on any of these gaps, so you can approve that work now. The domain menu and Home are design proposals. Build them after the baseline test, starting with the bar and Overview, and let the second round decide whether Hosting stays under "More".
