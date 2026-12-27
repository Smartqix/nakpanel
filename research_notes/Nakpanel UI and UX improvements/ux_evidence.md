# Evidence and standards for the UX of complex administrative web applications

Compiled 23-24 December 2026.

**How to read the labels**

Evidence strength:
- **[CS]** controlled study
- **[FT]** field telemetry or large usability programme
- **[STD]** published standard, law or regulator data
- **[EO]** expert opinion, including Nielsen Norman Group (NN/g) articles built on examples rather than reported data
- **[VP]** vendor or design-system practice

How far each source was checked:
- **(R)** the page or document itself was opened and read, through an extraction tool
- **(S)** only a search-result summary or abstract was seen. Do not quote (S) figures without opening the source.

Findings from before 2020 are marked **pre-2020**, with a note on whether they still hold. Those notes are the researcher's judgement unless a source is cited.

## 1. Navigation and structure for complex applications

### Takeaway
Prefer moderately broad, shallow, visible navigation with clear labels. Depth hurts, but extreme breadth is not best either. No controlled evidence was found that settles object-first against feature-first structure, so test that choice with a tree test.

### Cited Findings
- **Depth versus breadth [CS, pre-2020].** Greater depth harmed search performance, but a medium depth-and-breadth structure beat the broadest, shallowest one (CHI 1998) — [Larson and Czerwinski, Microsoft Research](https://www.microsoft.com/en-us/research/publication/web-page-design-implications-memory-structure-scent-information-retrieval/) (R, abstract). The structures were 8x8x8, 16x32 and 32x16 over 512 end nodes, with 8x8x8 slowest and 16x32 fastest on average — [Human Factors International review](https://www.humanfactors.com/newsletters/breadth_vs_depth_we_revisit_this_question.html) (S). Old, but about human search rather than technology, so it probably still holds. It tested content lookup, not admin work.
- **Three-click rule: not supported.** A 2003 study by Joshua Porter found neither drop-off nor dissatisfaction rose past three clicks. NN/g says the rule has no published data behind it — [NN/g, 3-click rule](https://www.nngroup.com/articles/3-click-rule/) (R). NN/g gives no sample size for the Porter study.
- **7 plus or minus 2: misapplied to menus.** A visible menu is a recognition task, so working-memory span does not cap the number of items — [Stephanie Walter](https://stephaniewalter.design/blog/your-menu-doesnt-need-millers-7±2-rule/) (S); [Dr. Dobb's](https://drdobbs.com/web-development/the-myth-of-seven-plus-or-minus-2/184412300) (S). [EO]
- **Left sidebar [EO, with eye-tracking cited].** Suits broad or growing structures. More than 7-9 top categories is acceptable, one working example has 13, and there is no hard maximum. Keep it visible on desktop, use text labels and not icons alone, front-load keywords, and put less important items at the bottom. NN/g, May 2021 — [NN/g, vertical navigation](https://www.nngroup.com/articles/vertical-nav/) (R). Cost: it takes horizontal space, so tablets need planned breakpoints.
- **Hidden navigation on desktop [FT, pre-2020].** In a June 2016 study (179 participants, six sites), people used navigation in 27% of desktop cases when it was hidden and 48% when visible. Content discoverability dropped by more than 20% on both desktop and mobile — [NN/g, hamburger menus](https://www.nngroup.com/articles/hamburger-menus/) (R). Discoverability is often misreported as falling by half; it is navigation *use* that nearly halved. Icon recognition has since improved, but NN/g still advises against hiding desktop navigation — [NN/g, icon recognizability](https://www.nngroup.com/articles/hamburger-menu-icon-recognizability/) (S). The study covered websites, not daily-use apps where people learn the layout.
- **Progressive disclosure [EO; some CS lineage, pre-2020].** Show the few most-used options first and defer the rest. More than two disclosure levels typically has low usability, though the article (Nielsen, Dec 2006) cites no study for that limit — [NN/g, progressive disclosure](https://nngroup.com/articles/progressive-disclosure/) (R). Carroll's "training wheels" studies found that people who started on a reduced interface later did better on advanced tasks — [NN/g, training wheels](https://www.nngroup.com/articles/training-wheels-user-interface/) (S). **Disputed:** an encyclopedia entry reports Carroll and Rosson saying no empirical evidence existed for progressive disclosure's effectiveness — [Interaction Design Foundation](https://ixdf.org/encyclopedia/progressive_disclosure.html) (S).
- **Mixed novice and expert use [EO].** NN/g's eight guidelines for complex apps (Nov 2020) include learning by doing, flexible pathways, staged disclosure and making key information salient. Most rest on examples, not data — [NN/g, complex application design](https://www.nngroup.com/articles/complex-application-design/) (R).
- **Tabs [EO].** Use for clearly grouped content that people do not need to compare. Use as few as possible, with one- or two-word labels. Do not put critical content in non-default tabs, and do not mix navigation tabs and in-page tabs in one control. If people must compare across tabs, one long page with subheadings is better. NN/g, Aug 2024 — [NN/g, tabs](https://www.nngroup.com/articles/tabs-used-right/) (R).
- **Object-first or task-first [EO/VP].** Advocates say navigation should be nouns — [UX Mastery](https://uxmastery.com/object-focused-vs-task-focused/) (S). One enterprise product documents both and recommends task-based navigation when users mostly perform a single action on an object — [CA Identity Manager docs](https://ftpdocs.broadcom.com/cadocs/0/CA%20IdentityMinder%20r12%206-ENU/Bookshelf_Files/HTML/idocs/2007634.html) (S). No comparative study was found.
- **Hub or dashboard page [VP].** AWS Cloudscape says a dashboard can be the default landing page for returning users and should be the first link in the side navigation — [Cloudscape, service dashboard](https://cloudscape.design/patterns/general/service-dashboard/) (R).
- **Command palettes: no direct study found.** Related work on shortcuts shows many users never leave menus — [Bailly et al., 2022 model](https://hal.sorbonne-universite.fr/hal-03537963/document) (S). Showing the shortcut when the menu command is used produced an early, sustained switch in one study [CS, pre-2020] — [Scarr et al., Blur](https://csse.canterbury.ac.nz/andrew.cockburn/papers/blur.pdf) (S).

### Inferences
- Two navigation levels plus in-page tabs is a defensible ceiling. Treat any fourth level as a redesign signal.
- An object-first frame (site, domain, mailbox, database) with task shortcuts on the home page suits both audiences, but this is a design hypothesis.
- A command palette is an accelerator for administrators and resellers. It should never be the only route to a function, and it will do little for people who log in a few times a year.

### Gaps
- No controlled evidence on object-first versus feature-first navigation, sidebar item counts, hub pages or command palettes in admin tools.
- Cloudscape's side-navigation guidance could not be read (content truncated).

## 2. Forms and setup wizards

### Takeaway
Cut visible fields first, because field count matters more than step count. Use a wizard only for long, infrequent or branching setup. Validation timing is genuinely disputed. Validating on submit, with server-side checks, an error summary and inline messages, is the safest baseline.

### Cited Findings
- **Guideline-following forms work [CS, pre-2020].** An eye-tracking experiment (N=65, CHI 2014) applied 20 guidelines to real company forms. Improved forms were faster, needed fewer submission attempts and scored higher on satisfaction — [Seckler et al.](https://research.google/pubs/designing-usable-web-forms-empirical-evaluation-of-web-form-improvement-guidelines/) (S). Stating format rules in advance had the largest positive effect. Errors beside the field cut completion time, and labels above fields reduced eye movements — [Google Research blog](https://research.google/blog/simple-is-better-making-your-web-forms-easy-to-use-pays-off/) (R). Likely still valid.
- **Field count beats step count [FT].** The average checkout in 2024 had 11.3 fields over 5.1 steps. UX performance falls as fields rise, while step count matters little until about 8 steps. Baymard says most checkouts need only 8 fields — [Baymard, June 2024](https://baymard.com/blog/checkout-flow-average-form-fields) (R). Checkout, not admin setup: transfer the principle, not the number 8.
- **Single page or wizard: a usable threshold [VP].** Single page for 2 to 15 primary fields or up to 5 groups. Wizard for more than 16 fields or more than 5 groups, where creation is infrequent and choices cannot be changed later. Modal for a single field. Show a field as primary only if it has no good default or at least 80% of users expect to set it; put the rest in an additional section with defaults — [Cloudscape, create patterns](https://cloudscape.design/patterns/resource-management/create/) (R). This is vendor practice, not a tested limit.
- **When wizards suit [EO, pre-2020].** Infrequent processes, novices and branching. Avoid for repeated tasks, or where people must compare across steps. Show all steps, use descriptive button labels, allow save and resume, and make each step self-sufficient. NN/g, June 2017 — [NN/g, wizards](https://www.nngroup.com/articles/wizards/) (R). Still consistent with current design systems.
- **One thing per page [FT, government services].** GOV.UK's default is one question per page. It makes an exception for internal services where staff repeat and switch between tasks quickly — [GOV.UK, question pages](https://design-system.service.gov.uk/patterns/question-pages/) (R). That exception fits experienced administrators.
- **Paged or single-page completion: mixed evidence.** Two large volunteer web studies found one-at-a-time presentation caused no more drop-out [CS] — [PubMed 22615808](https://www.pubmed.gov/22615808/) (S). Earlier PC-era tests found little difference — [SurveyMonkey review](https://surveymonkey.com/curiosity/pros-cons-of-scrolling-and-multiple-pages-in-surveys) (S). These are surveys, not setup tasks.
- **Progress indicators in forms [FT].** GOV.UK advises testing without one first. One service removed a 12-step indicator with no effect on completion rate or time — [GOV.UK, question pages](https://design-system.service.gov.uk/patterns/question-pages/) (R). This conflicts with NN/g's advice to show the full step list.
- **Optional fields.** Label the optional ones "(optional)" and do not use asterisks for mandatory fields — [GOV.UK, question pages](https://design-system.service.gov.uk/patterns/question-pages/) (R). Telling optional from mandatory fields was the point participants raised most in the 2014 experiment — [Google Research blog](https://research.google/blog/simple-is-better-making-your-web-forms-easy-to-use-pays-off/) (R).
- **Single column [FT].** Fewer skipped and misread fields than multi-column. Exception: 2-3 inputs that form one entity, such as a date. Oct 2023, no participant count given — [Baymard, multi-column forms](https://baymard.com/blog/avoid-multi-column-forms) (R).
- **When to validate: disputed.**
  - *After submit:* two studies (77 and 90 participants, 2007) found it best to show errors once the whole form is completed [CS, pre-2020] — [Bargas-Avila et al. record](https://bvbvf1.bib-bvb.de/vufind/PrimoRecord/cdi_proquest_miscellaneous_57685014) (S). GOV.UK also says not to validate on leaving a field, and always to validate on the server — [GOV.UK, validation](https://design-system.service.gov.uk/patterns/validation/) (R).
  - *On leaving the field:* a 2009 test (N=22) found 22% more success, 22% fewer errors and 42% less time than submit-only. Validating while typing was slower than validating after [CS, small, pre-2020] — [A List Apart](https://alistapart.com/article/inline-validation-in-web-forms/) (R). Baymard (Jan 2024) recommends checking on blur, clearing the error as soon as the value becomes valid, and never validating early; 31% of benchmarked sites had no inline validation [FT] — [Baymard, inline validation](https://baymard.com/blog/inline-form-validation) (R).
  - *Agreement:* never show an error before the person has finished the field.
- **Error messages [VP/EO].** Say what is wrong and what to do next, without blame, jargon or raw machine output as the main message. Put technical detail in an expandable section. State constraints before the error occurs — [Cloudscape, error messages](https://cloudscape.design/patterns/general/errors/error-messages/) (R). Keep the values entered, put an error summary at the top and move focus to it, and prefix the page title with "Error:" — [GOV.UK, validation](https://design-system.service.gov.uk/patterns/validation/) (R).
- **Submit buttons.** Keep them enabled and explain what is missing, because disabled controls cannot take focus — [HashiCorp Helios, disabled patterns](https://helios.hashicorp.design/patterns/disabled-patterns) (R). [VP]
- **Review step [EO].** GOV.UK recommends a check-answers page with a Change link per section that returns straight to the review. It claims fewer errors but publishes no figures on the page — [GOV.UK, check answers](https://design-system.service.gov.uk/patterns/check-answers/) (R).

### Inferences
- Defensible hybrid for a server-rendered panel: server validation on submit as the base, plus on-blur checks only for fields with costly or knowable errors (domain format, username taken, password length).
- Creating a hosting account suits a short single page for administrators and a guided flow for first-time customers. Review steps earn their place when a choice cannot be changed later or costs money.

### Gaps
- No study of setup wizards in hosting or server tools. The 2007 and 2009 validation studies are small and old, and no modern replication was found.

## 3. Long-running background work

### Takeaway
The 0.1, 1 and 10 second limits remain the working standard. Beyond 10 seconds, show real progress and let people leave. Report partial failure item by item and retry only what failed.

### Cited Findings
- **Response-time limits [EO on older research, pre-2020].** 0.1 s feels instant, 1 s keeps the flow of thought, 10 s holds attention. Past 10 s, show percent done and a clear way to interrupt. Based on Miller 1968 and Card et al. 1991; web update 2014 — [NN/g, response times](https://www.nngroup.com/articles/response-times-3-important-limits/) (R). Still the common reference, but treat them as orders of magnitude.
- **Which indicator.** Nothing under about 1 s, a looped indicator for 2-9 s, and percent-done from 10 s. Use "3 of 50" for record-by-record work — [NN/g, progress indicators, Oct 2014](https://www.nngroup.com/articles/progress-indicators/) (R). The same page reports a University of Nebraska-Lincoln study in which people who saw a moving bar waited about three times longer and were more satisfied than those with no indicator [CS, pre-2020].
- **Notification type [EO].** Tie validation to the input, use passive notifications only for non-urgent events, and never use a passive notice for something the user must understand — [NN/g, Jan 2024](https://www.nngroup.com/articles/indicators-validations-notifications/) (R).
- **Avoid toasts for results that matter [VP, WCAG-based].** GitHub recommends against toasts, citing WCAG 2.2.1, 1.3.2, 2.1.1 and 4.1.3. For long tasks use a persistent banner, plus email or another notification — [GitHub Primer, toasts](https://primer.style/accessibility/toasts/) (R). **Conflict:** SAP Fiori uses a toast when every item succeeds (below).
- **Partial failure [VP].** SAP Fiori separates full success, full failure and partial processing. For partial results it states how many of the total could not be processed, lists them, offers retry or skip, and keeps the items selected — [SAP Fiori, processing multiple items](https://www.sap.com/design-system/fiori-design-web/v1-148/foundations/best-practices/global-patterns/messaging/processing-multiple-items) (S; direct fetch refused). Retrying a whole batch can keep failing on the same item — [API patterns essay](https://twirl.substack.com/p/the-api-patterns-atomicity-of-bulk) (S).
- **Optimistic updates: practitioner opinion only.** Commonly advised where success is near certain and the action is trivial to reverse, and advised against for destructive, financial or server-validated actions — [optimistic UI guide](https://camoa.github.io/dev-guides/js/interaction-craft/optimistic-ui) (S); [contrary view](https://dev.to/criscmd/why-i-never-use-optimistic-updates-and-why-you-might-regret-it-too-4jem) (S). No study found.
- **Saving [VP].** Explicit save is the default for forms. Autosave suits toggles where people expect an instant effect, and it needs clear status. If a save fails, keep the user's data — [GitHub Primer, saving](https://primer.style/product/ui-patterns/saving/) (R).
- **Do not say "nothing here" while still loading.** NN/g calls this especially harmful — [NN/g, empty states, Sept 2021](https://nngroup.com/articles/empty-state-interface-design) (R).

### Inferences
- Server work (backups, certificates, DNS, account creation) can fail after acceptance, so show "queued", "running", "finished" and "failed" rather than an optimistic "done".
- Give each job a permanent page with a plain-language summary first and the raw log behind a disclosure. If percent done cannot be known, show the named step and elapsed time instead of an invented percentage.

### Gaps
- No empirical work found on job logs, optimistic UI and trust, or partial-failure wording.

## 4. Destructive actions

### Takeaway
Habituation to repeated warnings is well evidenced. Match friction to severity: no dialog for trivially reversible actions, undo or a recovery period where possible, a specific confirmation for costly ones, and typed confirmation only for rare, irreversible ones.

### Cited Findings
- **Habituation is real and fast [CS].** Over a five-day work week, fMRI and eye tracking showed attention to warnings falling, with partial recovery between days. In a three-week field experiment, adherence fell for standard warnings but dropped more slowly and stayed high for warnings that changed appearance (MIS Quarterly 2018, pre-2020) — [Vance et al.](https://aisel.aisnet.org/misq/vol42/iss2/3) (R, abstract).
- **Familiar-looking dialogs get accepted [CS/FT, pre-2020].** In a CHI 2010 field experiment, people accepted more readily the more a dialog looked like a licence agreement — [Böhme and Köpsell](https://fis.tu-dresden.de/portal/en/publications/trained-to-accept-a-field-experiment-on-consent-dialogs(b9864931-8f8a-4b69-b2e4-7f546272b0fa).html) (S). An often-repeated figure of 80,000 users could not be confirmed.
- **Forcing attention to the key fact helps [CS, pre-2020].** With "inhibitive attractors", people were two to three times more likely to make an informed decision (SOUPS 2013) — [Bravo-Lillo et al.](https://microsoft.com/en-us/research/wp-content/uploads/2016/02/a6_Bravo-Lillo.pdf) (S).
- **Making people interact with the key text resists habituation [CS, pre-2020].** In a 2014 replication, habituation cut the share of people who noticed a change three-fold in the plain dialog. Two designs that forced interaction with the text field holding the change were "resilient to habituation"; some other designs were not — [Bravo-Lillo et al., SOUPS 2014](https://www.usenix.org/conference/soups2014/proceedings/presentation/bravo-lillo) (R, abstract). This is the closest experimental support for typed confirmation. It tested noticing a change in a pop-up, not deletion.
- **Counter-evidence: warnings can work, and design decides [FT, pre-2020].** Over 25 million browser warning impressions, about 10% (Firefox) and 25% (Chrome) of malware and phishing warnings were bypassed, against 70.2% for Chrome's SSL warning — [Akhawe and Felt, 2013](https://research.google/pubs/alice-in-warningland-a-large-scale-field-study-of-browser-security-warning-effectiveness/) (R, abstract). "Nobody reads dialogs" is therefore too strong.
- **Confirmation dialogs [EO, pre-2020, reviewed Aug 2026].** Only for serious consequences. Name the item, label buttons with outcomes ("Delete file" and "Keep file"), avoid a default Yes, and "go to great lengths to provide undo". Reserve typing a word for the most dangerous and rare actions, because frequent use makes it automatic too — [NN/g, confirmation dialogs](https://www.nngroup.com/articles/confirmation-dialog/) (R).
- **Three-tier rule [VP].** One-click delete for low-risk items that are easy to recreate. Simple confirmation where recreation takes effort. Written confirmation where the result is serious, irreversible or cascading, including bulk deletion of critical items. State prerequisites such as taking a snapshot — [Cloudscape, delete](https://cloudscape.design/patterns/resource-management/delete/) (R).
- **Undo versus confirmation: argued, not measured.** Only essays were found, for example [MSDN Magazine, 2005](https://learn.microsoft.com/en-us/archive/msdn-magazine/2005/march/%7B-end-bracket-%7D-to-confirm-is-useless-to-undo-divine) (S).

### Inferences
- Security-warning studies are the best available proxy for delete dialogs, but it is a transfer: those warnings are unsolicited, whereas the user starts a delete.
- For hosting, "undo" usually means suspend first, a grace period, or restore from backup. Say plainly which applies, how long it lasts and what is not covered.
- Typing the item's name is better supported than typing a fixed word such as DELETE. The name differs each time and makes the person process which object is affected, which matches the 2014 finding. NN/g's caution still applies: if used often, it becomes automatic. No study was found that measures it on deletion.

### Gaps
- No controlled comparison of undo, dialogs and typed confirmation by error rate.

## 5. Data tables

### Takeaway
Design for four tasks: find, compare, view or edit one, act on many. Keep real tables on phones and scroll them inside a container, or cut columns. Do not convert everything to stacked cards by default.

### Cited Findings
- **Four tasks and core rules [EO, from NN/g testing and eye tracking].** First column is a human-readable identifier. Order columns by importance. Freeze headers when the table exceeds the screen. Make active filters obvious. Hiding or reordering columns must not require dragging. Inline row actions suit one or two actions. Avoid modals for deep row editing because they hide neighbouring rows. NN/g, Apr 2022 — [NN/g, data tables](https://nngroup.com/articles/data-tables) (R).
- **Bulk actions [EO].** Checkbox selection, a contextual action bar, Select All, clear feedback and undo — [NN/g, bulk actions](https://www.nngroup.com/videos/bulk-actions-design-guidelines/) (S). A practitioner source warns about selection that silently covers only the current page — [DEV Community](https://dev.to/137foundry/why-data-tables-fail-and-how-to-fix-the-most-common-ux-mistakes-4keo) (S).
- **Density [VP].** Comfortable by default, compact as a user choice for data-heavy views, applied across the whole app. Compact spacing is not fully applied to alerts, validation messages or dropdowns — [Cloudscape, content density](https://cloudscape.design/foundation/visual-foundation/content-density/) (R). No measured benefit is cited. Compact rows must still meet the 24 px target rule (section 8).
- **Pagination or infinite scroll [FT/CS, pre-2020].** Baymard found infinite scroll could be downright harmful for search results and on mobile, and favoured "Load more" with lazy loading for shops — [Smashing Magazine, 2016](https://smashingmagazine.com/2016/03/pagination-infinite-scrolling-load-more-buttons) (S). Mobile search users with pagination were more likely to find relevant documents — [Microsoft Research](https://www.microsoft.com/en-us/research/?p=434346) (S). Neither tested admin tables.
- **Tables on small screens.**
  - WCAG 1.4.10 excepts data tables from the 320 CSS px reflow rule, but not the headings, search fields and pagination around them, nor ordinary cell content [STD] — [W3C, Understanding Reflow](https://www.w3.org/WAI/WCAG22/Understanding/reflow.html) (R).
  - A scrollable wrapper that is keyboard-focusable and labelled keeps table semantics. The author reports it performs better for all users than their own reflowed version, but publishes no data [EO] — [Adrian Roselli, 2020, updated Oct 2026](https://adrianroselli.com/2020/11/under-engineered-responsive-tables.html) (R).
  - No controlled comparison of stacked cards and scrolling tables was found. Guidance says cards suit short, independent records and hinder comparison.

### Inferences
- Use numbered pagination for admin lists: it gives position, a stable URL, a small server response and a clear scope for Select All. Always state "25 on this page" versus "all 312 matching".
- On phones, show identifier, status and one key value with a link to the record. Use a scrolling table where people compare numbers.

### Gaps
- No evidence-based ideal rows per page, column count or row height was found.

## 6. Dashboards, alerts, status language and colour

### Takeaway
A home page should answer "is anything wrong, and what do I do next?". Send only alerts that need action, and never signal state by colour alone.

### Cited Findings
- **Purpose [VP].** Dashboards serve monitoring, investigating or informing. Use a fixed layout when order matters, and do not mix fixed and configurable items — [Cloudscape, service dashboard](https://cloudscape.design/patterns/general/service-dashboard/) (R).
- **Alert only on what needs action [EO, large-scale practice, pre-2020].** Google's SRE book says "Every page should be actionable". People can respond with urgency only a few times a day. Less urgent problems belong on a dashboard, and rarely used rules (less than about once a quarter) are candidates for removal. Watch latency, traffic, errors and saturation — [Google SRE book](https://sre.google/sre-book/monitoring-distributed-systems/) (R). Written for on-call engineers, not small-business owners.
- **Alert fatigue [CS, observational, pre-2020].** Among 112 clinicians, acceptance fell 30% for each extra reminder per encounter, and 10% for each five-point rise in the share of repeats — [Ancker et al., 2017](https://link.springer.com/10.1186/s12911-017-0430-8) (S). **Often misquoted** as 30% per repeated alert. The same study found no decline over time for a newly deployed alert — [PMC full text](https://pmc.ncbi.nlm.nih.gov/articles/PMC5387195) (S). Clinical data, so transfer the direction and not the number.
- **Status indicators [VP].** Use at least two of colour, shape and symbol, paired with text. Non-text contrast of at least 3:1. More than five or six indicators can overwhelm. A grouped status takes the most severe state. If no action is needed, use plain text — [IBM Carbon, status indicators](https://carbondesignsystem.com/patterns/status-indicator-pattern/) (R).
- **Colour vision.** Red-green deficiency affects about 8% of men and 0.4% of women of European descent, with rates varying by ancestry — [2012 review, PubMed](https://pubmed.ncbi.nlm.nih.gov/22472762/) (S).

### Inferences
- Suggested home-page order: problems needing action, then limits about to be reached, then running or failed jobs, then shortcuts to frequent tasks. Usage charts come last, unless they lead to a decision.
- Status words should name the condition and consequence ("Certificate expires in 5 days, visitors will see a warning") rather than an internal state.
- Group repeats into one alert with a count, which follows from the repeat finding above.

### Gaps
- No study found of home pages in hosting panels, or of alert volumes suited to occasional users.

## 7. Empty states, onboarding, contextual help and plan limits

### Takeaway
Help people at the point of need instead of with an upfront tour. Tours have measured evidence against them. Plan-limit patterns rest on vendor practice alone.

### Cited Findings
- **Upfront tutorials did not help [CS].** Test with 70 people on four iPhone apps: success 91% for readers and 94% for skippers (not significant), time 93.5 s and 85.2 s (not significant), and readers rated tasks harder (4.92 against 5.49 of 7, p=0.047) — [NN/g, Mar 2020](https://www.nngroup.com/articles/mobile-tutorials/) (R). Limits: simple tasks and "deck of cards" tutorials only, so it does not disprove checklists or guided setup.
- **Empty states [EO].** State what is true, explain what the area is for, and link directly to the first action. Never leave a blank container — [NN/g, Sept 2021](https://nngroup.com/articles/empty-state-interface-design) (R).
- **Limit reached [VP].** Hide the create action at the limit. If the user can raise the limit, offer that; if not, explain the limit and tell them how to upgrade or whom to ask. Keep upgrade prompts restrained — [HashiCorp Helios](https://helios.hashicorp.design/patterns/disabled-patterns) (R).
- **Permissions [VP].** Hide actions a role can never use. If someone lands on a page they cannot open, say why and give a next step — [HashiCorp Helios](https://helios.hashicorp.design/patterns/disabled-patterns) (R).
- **Warn early [EO, weak].** Practitioner guides suggest notices at 80% and 90% of quota, and naming which limit was hit and when it resets — [SaaS quota patterns](https://www.saasui.design/blog/saas-usage-quota-limits-ux-patterns) (S). The percentages are convention, not evidence.

### Inferences
- A short checklist built from real account state (domain connected, certificate active, mailbox made, backup run) is easier to defend than a tour. It should tick itself off, be dismissible and disappear when done.
- For customers of a reseller, the "how to get more" action should point to that reseller, not to a generic upgrade page.
- Replacing a hidden action with an explanation in the same place avoids "where did the button go?".

### Gaps
- No controlled evidence was found for onboarding checklists in admin tools or for plan-limit messaging.

## 8. WCAG 2.2 AA, the legal position in 2026, and common audit findings

### Takeaway
Build to WCAG 2.2 AA. The European Accessibility Act targets consumer services, so a panel sold only to businesses is not clearly in scope. A host's consumer sign-up and purchase flow is the stronger case. This is not legal advice.

### Cited Findings
- **New criteria that matter most [STD]** — [W3C, What's new in WCAG 2.2](https://www.w3.org/WAI/standards-guidelines/wcag/new-in-22/) (R):

| Criterion | Level | Rule | What to check in an admin tool |
|---|---|---|---|
| 2.4.11 Focus Not Obscured | AA | A focused control is not entirely hidden by author content | Sticky headers, bulk-action bars, cookie banners. CSS `scroll-padding` is a listed technique — [W3C](https://www.w3.org/WAI/WCAG22/Understanding/focus-not-obscured-minimum.html) (R) |
| 2.5.7 Dragging | AA | Anything done by dragging also works with a single pointer without dragging | Reordering columns, widgets, DNS records; file upload |
| 2.5.8 Target Size | AA | At least 24 by 24 CSS px, or enough spacing | Icon buttons in dense rows. 20 px targets pass only with 4 px gaps. Inline text links are excepted. 44 px is the AAA figure — [W3C](https://www.w3.org/WAI/WCAG22/Understanding/target-size-minimum.html) (R) |
| 3.2.6 Consistent Help | A | Help, where repeated, stays in the same relative order | Support link and documentation link |
| 3.3.7 Redundant Entry | A | Information already given in a process is filled in or selectable | Setup wizards |
| 3.3.8 Accessible Authentication | AA | No memory or transcription test without an alternative | Allow paste and autofill, including for one-time codes. WebAuthn supports the criterion — [W3C](https://www.w3.org/WAI/WCAG22/Understanding/accessible-authentication-minimum.html) (R) |

- 4.1.1 Parsing was removed in WCAG 2.2 — [W3C](https://www.w3.org/WAI/standards-guidelines/wcag/new-in-22/) (R).
- **European Accessibility Act scope [STD].** Applies to listed services provided to consumers after 28 June 2025, including e-commerce, banking and electronic communications — [Directive 2019/882, Art. 2](https://www.legislation.gov.uk/eudr/2019/882/article/2/adopted) (R). "Consumer" means a natural person acting outside their trade. E-commerce means services at a distance aimed at concluding a consumer contract — [Art. 3](https://www.legislation.gov.uk/eudr/2019/882/article/3/adopted) (R). Micro-enterprises providing services (under 10 staff, and at most EUR 2 million turnover or balance sheet) are exempt — [Art. 4(5)](https://www.legislation.gov.uk/eudr/2019/882/chapter/II/adopted/data.html) (R). Hosting panels are not named. Commentators disagree on business-only SaaS.
- **Technical standard.** EN 301 549 v4.1.1, published 2 Sept 2026, adopts WCAG 2.2 AA. It was not yet cited in the Official Journal when last checked by Deque, which expected 22 January 2027 — [Deque](https://www.deque.com/blog/en-301-549-v4-1-1-is-final-what-changed-what-it-means-and-what-you-should-do/) (R). The Commission's page, updated 23 Nov 2026, still lists v3.2.1 (WCAG 2.1) as the latest harmonised version — [European Commission](https://digital-strategy.ec.europa.eu/en/policies/web-accessibility-directive-standards-and-harmonisation) (R). Recheck before publishing.
- **Enforcement is live but varied** — [Level Access, 2026](https://www.levelaccess.com/blog/eaa-compliance-in-2026-how-enforcement-has-evolved-and-what-to-expect-next/) (R, vendor summary). A Caen court (4 June 2026) gave Carrefour six months, with EUR 500 per day for delay. A Lille court (5 May 2026) dismissed the Auchan case, now under appeal. Czech fines were EUR 800-1,000 for missing statements. The Dutch regulator contacted sellers outside the EU. Some web sources wrongly credit the Carrefour order to Lille on 5 May; [Deque](https://www.deque.com/blog/frances-major-court-decision-supporting-digital-accessibility-under-the-eaa/) (R) also places it in Caen on 4 June. The judgments themselves were not read.
- **United States.** The Title II web rule (WCAG 2.1 AA) for state and local government was delayed to 26 April 2027 for populations of 50,000 or more, and 26 April 2028 for smaller bodies — [Federal Register, 20 Apr 2026](https://www.govinfo.gov/content/pkg/FR-2026-04-20/html/2026-07663.htm) (R). It binds public bodies, and suppliers only through contracts.
- **Common failures, public home pages [FT].** In February 2026, 95.9% had detectable WCAG failures, averaging 56.1 per page. Low-contrast text 83.9%, missing alt text 53.1%, missing form labels 51%, empty links 46.3%, empty buttons 30.6%. A third of inputs (33.1%) were not properly labelled. Pages with ARIA averaged 59.1 errors against 42 without, though WebAIM notes those pages were also more complex — [WebAIM Million 2026](https://webaim.org/projects/million/) (R).
- **Admin-tool findings (one product family).** WordPress testers reported focus being lost after actions — [Make WordPress Accessibility, 2015](https://make.wordpress.org/accessibility/2015/03/15/extra-issues-found-by-the-wpa11y-test-team/) (S, pre-2020). Focus loss was still being fixed in 2026 — [WordPress 7.1 notes](https://make.wordpress.org/core/2026/08/13/accessibility-improvements-in-wordpress-7-1/?output_format=md) (S).

### Inferences
- Highest-value checks for a panel: contrast, labels on filters and row controls, names for icon buttons, focus after an in-page update or dialog, targets in dense rows, and status announced to screen readers.
- Partial page replacement raises the risk of lost focus and unannounced change, so test it specifically.

### Gaps
- No aggregate dataset of audits of authenticated admin tools was found. WebAIM covers home pages only.
- No authoritative ruling was found on whether a hosting control panel falls under the Act.

## 9. Performance as UX, and connectivity in Ghana and West Africa

### Takeaway
Meet Core Web Vitals at the 75th percentile and budget bytes for old phones. Median network speeds in Ghana are decent. The harder limits are older devices, uneven coverage, and the cost of data outside a bundle.

### Cited Findings
- **Thresholds [STD-like, vendor-defined].** LCP at most 2.5 s, INP at most 200 ms, CLS at most 0.1, each at the 75th percentile, split by mobile and desktop — [web.dev](https://web.dev/articles/vitals) (R, updated Oct 2024). Supporting: TTFB under 0.8 s, FCP under 1.8 s — [Web Almanac 2025](https://almanac.httparchive.org/en/2025/performance) (R).
- **State of the web, July 2025 [FT].** 48% of mobile sites and 56% of desktop sites pass all three. Mobile good rates: LCP 62%, INP 77%, CLS 81%, TTFB 44% — [Web Almanac 2025, performance](https://almanac.httparchive.org/en/2025/performance) (R).
- **Page weight.** Median inner page on mobile 1,769 KB. Median mobile inner-page JavaScript 660 KB, CSS 80 KB, fonts 119 KB — [Web Almanac 2025, page weight](https://almanac.httparchive.org/en/2025/page-weight) (R). The chapter gives conflicting medians in places, including fonts, so cite with care.
- **Budget [EO, data-based].** Baseline of a Galaxy A24-class phone, 9 Mbps down and 100 ms round trip. For a 3-second load: 2.0 MiB total with 0.3 MiB JavaScript for script-light pages — [Alex Russell, Nov 2025](https://infrequently.org/2025/11/performance-inequality-gap-2026/) (R). These are ceilings for a global 75th-percentile user, not targets.
- **Ghana speed [FT].** Ookla median mobile download 50.87 Mbps and 30 ms latency in August 2026, ranked 95th. Opensignal averages of about 28, 26 and 19 Mbps for the three operators, with 4G available in about 87%, 78% and 64% of tests — [Roami guide citing both](https://www.roamiapp.com/carriers/ghana-esim-carrier-guide/) (R, secondary; Ookla's own page was blocked). The two firms measure different things, so do not average them.
- **Devices [STD, industry data].** 50% of mobile internet subscribers in Sub-Saharan Africa still use feature phones or 3G smartphones, against 13% globally. Only 25% of the population uses mobile internet; 4G covers 81% — [GSMA, State of Mobile Internet Connectivity 2026](https://www.gsma.com/somic/wp-content/uploads/2026/09/The-State-of-Mobile-Internet-Connectivity-2026.pdf) (R).
- **Ghana devices.** 27.4 million smartphones, 5.1 million feature phones and 11.8 million basic phones in Q1 2026 — [NCA Statistical Bulletin Q1 2026](https://nca.org.gh/wp-content/uploads/2026/06/Q1_2026_Statistical_Bulletin.pdf) (R).
- **Cost, out of bundle.** The average default tariff in Ghana was GHS 0.14 per MB in Q1 2026 — [NCA](https://nca.org.gh/wp-content/uploads/2026/06/Q1_2026_Statistical_Bulletin.pdf) (R).
- **Cost, in bundle: sources conflict.** $0.40 per GB (Cable.co.uk) against $0.96 (NCA), reported Feb 2025 — [Citi Newsroom](https://citinewsroom.com/2025/02/data-cost-in-ghana-remains-high-despite-low-cost-ranking/) (R).
- **Affordability, region.** 20 GB costs 14% of average monthly income in Sub-Saharan Africa and 44% for the poorest fifth — [GSMA 2026](https://www.gsma.com/somic/wp-content/uploads/2026/09/The-State-of-Mobile-Internet-Connectivity-2026.pdf) (R).

### Inferences
- At GHS 0.14 per MB, an uncached page at the 1,769 KB median costs about GHS 0.25, and a 300 KB page about GHS 0.04. Most users buy bundles, so this is the worst case.
- Suggested budget for a server-rendered panel, stricter than the ceilings above and a judgement rather than a published standard: first visit at most 300-400 KB compressed, JavaScript at most 100 KB, one or two subset font files or system fonts, and later pages under 50 KB with long-lived caching.
- "Ghana has slow internet" is too simple. Design for variability, latency to a distant server, old phones and dropped connections: resumable uploads, jobs that survive a closed tab, and forms that keep their values.
- Business owners who buy hosting probably have better devices than the regional average. Real-user measurement should replace these proxies.

### Gaps
- No Chrome UX Report breakdown for Ghana or West Africa was found. It is available in public datasets but was not queried.
- Speeds for francophone West Africa were found only as unlabelled, probably fixed-line, figures, so they are omitted.

## 10. Security UX

### Takeaway
Offer passkeys alongside passwords and app codes, ask for fresh authentication only before risky actions, and make acting as another user impossible to miss and fully logged.

### Cited Findings
- **Passwords [STD].** NIST SP 800-63B-4 (July 2025): at least 15 characters when used alone, 8 with multi-factor. No composition rules, no periodic change, check against a blocklist, allow password managers and autofill, and offer a show-password option — [NIST SP 800-63B-4](https://pages.nist.gov/800-63-4/sp800-63b.html) (R). Binding on US federal systems, good practice elsewhere.
- **Session limits [STD].** AAL2: re-authenticate at least every 24 hours and after 1 hour idle (both "should"). AAL3: 12 hours ("must") and 15 minutes idle ("should"). AAL2 must offer a phishing-resistant option — [NIST, AAL](https://pages.nist.gov/800-63-4/sp800-63b/aal) (R). After an idle timeout at AAL2, a password or biometric alone may be enough — [NIST](https://pages.nist.gov/800-63-4/sp800-63b.html) (R).
- **Passkeys [VP, industry-reported].** 93% sign-in success against 78% for traditional multi-factor, saving 27 seconds on average, and 36% of successful sign-ins — [FIDO Passkey Index, Oct 2026](https://fidoalliance.org/passkey-index-2026/) (R). FIDO promotes passkeys, the data are participant-reported, and the comparison group changed since 2025 — [Corbado analysis](https://www.corbado.com/blog/passkey-index-2026-enrollment-vs-usage.md) (S).
- **Re-authentication [EO/VP].** Require current credentials before changing password or email, and before sensitive transactions, without needless disruption — [OWASP Authentication Cheat Sheet](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html) (R). GitHub's "sudo mode" covers SSH keys, tokens, webhooks, member roles and recovery codes, and lasts two hours, reset by each sensitive action — [GitHub Docs](https://docs.github.com/en/authentication/keeping-your-account-and-data-secure/sudo-mode) (R).
- **Sign-in errors.** Use one generic message to avoid revealing which accounts exist. OWASP accepts that this costs usability — [OWASP](https://cheatsheetseries.owasp.org/cheatsheets/Authentication_Cheat_Sheet.html) (R). This is a deliberate exception to the "be specific" rule in section 2.
- **Impersonation [VP; no formal standard found].** Harness limits sessions to 30 minutes, shows a top banner with time left and an End Session button, tags every audit event with both identities, and blocks API key changes, password resets and two-factor changes while impersonating — [Harness docs](https://developer.harness.io/harness-platform/new-experience/harness-platform-resources/platform-access-control/user-impersonation) (R). ServiceNow blocks password changes for application admins during impersonation — [ServiceNow docs](https://www.servicenow.com/docs/r/platform-administration/user-administration/c_ImpersonateAUser.html) (S).

### Inferences
- Candidates for fresh authentication in a hosting panel: deleting an account or server, turning off two-factor, viewing or creating API and SSH keys, changing the owner's email, downloading a full backup, and entering another user's account.
- The impersonation banner should name the person, stay visible on every page, differ in more than colour, and carry a one-click exit.

### Gaps
- No usability study of impersonation banners or re-authentication frequency was found.

## 11. Measuring improvement

### Takeaway
Run small, repeated task tests on the real panel for each role, tree-test the menu before rebuilding it, and use UMUX-Lite or SUS only to track change over time.

### Cited Findings
- **Five users: true on average, risky alone [CS, pre-2020].** In a 60-person study, random groups of five found 85% of problems on average, but the worst group found 55% — [Faulkner 2003, via Fox 2015](https://www.fcsm.gov/assets/files/docs/C2_Fox_2015FCSM.pdf) (S). For one complex site, the first five found 35% — [same review, citing Spool and Schroeder 2001](https://www.fcsm.gov/assets/files/docs/C2_Fox_2015FCSM.pdf) (S). NN/g's own advice is several rounds of five — [NN/g](https://www.nngroup.com/articles/why-you-only-need-to-test-with-5-users/) (S). A later meta-analysis suggested 10 plus or minus 2 — [CACM 2012 discussion](https://cacm.acm.org/?p=43164) (S).
- **Task success.** Average completion is 78% over 1,189 tasks from 115 tests. It is an average, not a pass mark: below 70% on a first attempt without training is called unacceptable, and daily tasks should approach 100% — [MeasuringU, acceptable quality](https://measuringu.com/benchmark-quality/) and [UX benchmarks](https://measuringu.com/ux-benchmarks/) (S). If 8 of 8 people succeed, the one-sided 95% lower bound on the true rate is about 69% (own calculation, 0.05 to the power 1/8).
- **SUS.** The all-product average is 68, which is the 50th percentile and not 68%. A score of 80.3 is the top 10% — [MeasuringU, interpreting SUS](https://measuringu.com/interpret-sus-score/) (S; direct fetch refused).
- **SUS for business software [FT].** The 2025 average across 23 products (n=980) was 70.5, from 61.3 for GitHub to 81.5 for Slack. Earlier averages were 70 (2022) and 66 (2017) — [MeasuringU, business software 2025](https://measuringu.com/business-software-ux-2025/) (S; direct fetch refused). This is the best comparison point for a panel.
- **UX-Lite / UMUX-Lite.** Runs about three points above SUS taken at the same time. The 2025 reference median was 78.8 — [MeasuringU, grading scales](https://measuringu.com/grading-scales-for-the-ux-lite) (S). Do not compare it with the SUS average of 68.
- **Tree testing.** Median task success 62% over 98 studies (middle half 37-83%). 61-80% is rated good. Use 50 or more participants per tree when comparing structures — [NN/g, Jan 2024](https://nngroup.com/articles/interpreting-tree-test-results/) (R). It cannot judge layout or visual design — [NN/g, tree testing](https://www.nngroup.com/articles/tree-testing/) (R).

### Inferences
- Suggested product measures, all judgement: time from first login to a working website with a certificate; share of setups finished without support; job failure rate and success on retry; support tickets per 100 accounts by topic; recoveries after accidental deletion; share of sign-ins needing a reset; and 75th-percentile LCP and INP by role and country.
- Test customers and administrators separately. Averages across roles hide the infrequent user's problems.
- Self-hosted software cannot assume telemetry, so make measurement opt-in and local, and rely more on moderated tests.

### Gaps
- No SUS or UMUX-Lite benchmark for hosting panels was found, and no UX-Lite average for business software.

## Popular advice that does not hold up

- **"Everything within three clicks."** No published support (section 1).
- **"Menus should have 7 plus or minus 2 items."** A misreading of memory research (section 1).
- **"Nobody reads warnings."** Malware warnings were heeded most of the time; design and repetition decide (section 4).
- **"Add a confirmation to every action."** Repetition trains people to click through. Reserve dialogs for serious results, and typed confirmation for rare ones (section 4).
- **"Start with a product tour."** One measured test found no gain and harder-feeling tasks (section 7).
- **"Inline validation is always better."** Studies conflict; only premature validation is agreed to be harmful (section 2).
- **"Shorter wizards always win."** Field count matters more than step count (section 2).
- **"Five users find 85% of problems."** An average with a worst case of 55% in the same study (section 11).
- **"Alert acceptance falls 30% with every repeat."** The figure is per additional reminder per encounter (section 6).
- **"A SUS of 68 means 68% usable."** It is the average score (section 11).
- **"Turn tables into cards on mobile."** No comparative evidence, and WCAG does not require it (section 5).
- **"More ARIA means more accessible."** Pages with ARIA had more detected errors, though this is correlation (section 8).

## Limits of this evidence base

- Most admin-specific guidance is vendor practice or expert opinion. The controlled studies come mainly from security warnings, web forms, clinical alerts and consumer sites.
- NN/g and Baymard sell research and training, FIDO promotes passkeys, and accessibility vendors report on accessibility law. Their interests are worth noting in the report.
- Items marked (S) were seen only as search summaries. Open them before quoting exact figures in a final report.
- Several pages refused automated access, including Ookla, MeasuringU, SAP and two law-firm updates.
