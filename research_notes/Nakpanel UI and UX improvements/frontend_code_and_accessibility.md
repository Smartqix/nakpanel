# Nakpanel front-end code, accessibility and performance audit

Scope: commit 7820388, December 2026. Paths are relative to `internal/control/web/` unless they start with `../http/`, `cmd/`, `docs/`. Generated `*_templ.go` files ignored. Severity is for users unless marked "team". "Measured" = counted by script or in headless Chrome 1440x900 / 390x844 against pages rendered from the real templates with a small fixture; "Inferred" = reasoned from code.

**Method (applies to every number below)**
- Sizes: Node `zlib` gzip level 6 and brotli quality 11 on the files in `static/`.
- CSS counts: Python parser that tracks `@layer` / `@media` nesting over `assets/input.css` plus the nine feature stylesheets.
- Unused classes: every `.np-*` class in CSS searched in all `*.templ`, non-test `*.go`, `static/*.js` and `deploy/**/*.php`; classes reachable through a dynamic prefix (`"np-pill-" + x`, 14 prefixes) were treated as used.
- Accessibility: axe-core (WCAG 2.0/2.1/2.2 A and AA plus best-practice tags) on 47 rendered pages x 3 modes (1440 light, 1440 dark, 390 light), 141 runs. Pages were rendered through a Go test overlay, so nothing in the repo changed. A second fixture of 83 pages (including long domain, customer and subscription names) was used for reflow, keyboard, heading and id checks.
- Timings: headless Chrome, 390x844, cache off, 4x CPU slowdown. Slow 4G = 1.6 Mbps, 150 ms latency; 3G = 400 kbps, 400 ms. HTTP/1.1 local test server without TLS, so real figures over HTTP/2 will differ somewhat; before/after gaps are the useful part.
- Contrast: WCAG relative-luminance formula, translucent tokens composited over their real surface.

## 1. JavaScript, CSS and asset loading

### Takeaway
Nothing is compressed, cached or fingerprinted, and every page loads every feature's CSS and JS. A workspace page is 1.40 MB of assets on the wire where 0.58 MB (gzip) would do, and it is fetched again on every full page load. This is the cheapest large win in the front end.

### Cited Findings
- **HIGH. No compression.** The panel's own Go server serves assets with `http.ServeContent` and no encoding step (`assets.go:19-141`; server built at `cmd/panel/main.go:489-502`, started with `ListenAndServeTLS` at `cmd/panel/main.go:212`; no gzip/brotli code in the control plane's serving path). Measured with `Accept-Encoding: gzip, br, zstd`: `/app.css` returns 300,255 bytes, `/app.js` 310,447 bytes, no `Content-Encoding`. Workspace assets: **1,399,106 bytes raw, 580,807 gzip, 541,923 brotli** (without the font: 1,046,866 / 229,030 / 189,683, so text is 4.6x larger than it needs to be). Fix: pre-compress at build time, embed `.br` and `.gz`, and pick by `Accept-Encoding` with `Vary: Accept-Encoding`. Also gzip the HTML in `renderPage` (`../http/server.go:4214-4227`), but review BREACH exposure first because pages carry a CSRF token.
- **HIGH. No caching.** Measured response headers are only `Accept-Ranges`, `Content-Length`, `Content-Type`. `ServeContent` is called with `time.Time{}` everywhere (`assets.go:29` onward), so there is no `Last-Modified`; no `ETag` and no `Cache-Control` are set. The browser has nothing to revalidate with, so each full document load downloads everything again. In-panel fragment navigation avoids this, but login to dashboard, document-only routes, refreshes and new tabs do not. Fix: content-hash the URL (`/assets/app.<hash>.css`) and send `Cache-Control: public, max-age=31536000, immutable`; at minimum add a strong `ETag` from an embed-time hash.
- **HIGH. Every feature ships on every page.** `workspace.templ:31-35` links 6 stylesheets and `workspace.templ:29,90-109` loads 19 scripts on every authenticated route: CSS 393,125 raw / 66,497 gzip / 53,994 brotli; JS 642,824 / 159,983 / 133,465. Examples of route-specific code loaded everywhere: `git.js` 24,664, `domains.js` 30,095, `site-removal.js` 10,442, `plan-sync.js` 10,148, `backups.js` 9,913, `dns-template.js` 7,024, `mail.js` 6,693, `mail-import.js` 4,970, `passkeys.js` 3,192. Note: because fragment navigation swaps content without a new document, splitting needs a small loader that adds a route's script and stylesheet before the fragment mounts.
- **MEDIUM. Login loads the whole application.** `pages.templ:10-37` pulls full `app.css`, `interaction.js` and all 310,447 bytes of `app.js` for a two-field form. Login total: **980,834 raw, 475,683 gzip, 451,401 brotli** (628,594 raw without the font). The 2FA page (`pages.templ:49-82`) and error page (`../http/error_ui.go:22-40`) do the same; the error page needs `app.js` only for its "Go back" button (`app.js:5841`). Fix: a small `auth.css` (tokens, form, button) and an `auth.js` of a few KB.
- **MEDIUM. The font is the largest single file and is not subset.** `fonts/inter-variable.woff2` is 352,240 bytes (already compressed; gzip gives 351,777), 25% of workspace weight and 36% of login weight. It is declared once for weights 100-900 with no `unicode-range` (`assets/input.css:1-7`), while the design uses 400-700 only. There is no `<link rel="preload">` in any head (`pages.templ`, `workspace.templ:22-36`), so it is discovered only after CSS parses. `font-display: swap` is set, so text is visible meanwhile. Fix: subset to Latin and Latin Extended with a 400-700 weight range, split by `unicode-range`, preload the Latin file. Inferred: typically 50-110 KB for the Latin part; measure after subsetting.
- **LOW. Ace is loaded correctly, but is heavy.** Loaded only when a file editor is open (`workspace.templ:69-71`): `ace.js` 456,335 raw / 123,423 gzip, plus a mode on demand; `mode-php.js` is 507,023 / 126,316. Opening a PHP file therefore costs about 963 KB raw on top of the page. Compression alone brings that to about 250 KB.
- **Measured load times, and what gzip alone changes** (first contentful paint / load event):

| Page | Network | Today | With gzip only | Bytes today / gzip |
|---|---|---|---|---|
| Login | slow 4G | 3.34 s / 5.26 s | 0.75 s / 2.73 s | 983 KB / 478 KB |
| Login | 3G | 12.9 s / 20.6 s | 2.5 s / 10.4 s | same |
| Admin dashboard | slow 4G | 5.34 s / 7.54 s | 1.15 s / 3.41 s | 1,446 KB / 594 KB |
| Admin dashboard | 3G | 21.0 s / 29.9 s | 3.7 s / 13.1 s | same |
| Website overview | slow 4G | 5.41 s / 7.59 s | 0.78 s / 3.39 s | 1,460 KB / 594 KB |

  On a fast connection first paint is about 56 ms and layout shift is 0, so the problem is transfer, not rendering. The dashboard makes 28 requests; login makes 7.
- **Little of what is sent is used at load.** JavaScript executed during load: login 12,337 of 328,214 bytes (**4%**), dashboard 74,136 of 642,666 (**12%**), DNS page 10%. Some of the rest runs later on interaction. CSS rules that match anything on the page (selector matching, states such as hover counted as used): login **4%** of `app.css`; dashboard 19% of `app.css` and 17% of all six sheets; website DNS page 22% of all six. On the dashboard `git.css` matches 0%, `mail.css` 2%, `backups.css` 3%. (Chrome's own CSS coverage figure was discarded: it double counts nested layers.)

### Inferences
- Order of work by return: caching with hashed URLs, then compression, then font subset, then an auth bundle, then per-route splitting. The first two need no template redesign.
- HTTP/2 is on by default for Go TLS servers, so 27 requests are not the main cost; bytes and lack of caching are.

### Gaps
- Not measured over real TLS and HTTP/2 or on a physical phone. If an operator puts a proxy or CDN in front of the panel it may add compression; nothing in the repo configures one.

## 2. Design system adherence

### Takeaway
Colour discipline is excellent (no hardcoded colours outside the token blocks). Typography, spacing, breakpoints and component families are not governed: the scale exists as tokens but most rules ignore it, and there are several ways to render each common component.

### Cited Findings
- **Good.** Zero hex, `rgb()`, `hsl()`, `white` or `black` values outside `:root` blocks across all ten source stylesheets (parser result, 3,892 rules).
- **MEDIUM (team, visible drift). The type scale is mostly bypassed.** 686 `font-size` declarations, 26 distinct values. The spec allows six sizes (`docs/UI_UX_DESIGN_SYSTEM.md` section 4; tokens at `assets/input.css:473-478`). Off-scale: `11px` 48 times (e.g. `assets/input.css:821, 907, 1250`), `15px` 37 (`:85, 90, 94`), `18px` 14, `20px` 11, `24px` 2, `26px` 2, `17px` 2. Only 87 of 686 (13%) use a `--np-text-*` token. Fix: replace literals with tokens, add one display size if 18-20px is really needed, then fail the build on literal `font-size`.
- **MEDIUM. 11px text.** 48 rules sit below the spec's 12px floor; the existing test only blocks 9px and limits 10px (`design_system_test.go`, `TestComponentSystemCascadeAndTypographyGuardrails`). Fix: extend the guard to 11px.
- **LOW. Weights off the spec.** `650` is used 17 times and `550` once (`static/operations.css:78`), `700` 11 times (`assets/input.css:67, 191, 192`), while the spec uses 600 for headings.
- **LOW (team). Spacing.** 35 distinct pixel values across `gap`, `padding`, `margin`, including 5, 7, 9, 11, 13, 15, 22, 26, 30, 35, 38 and 42px. `10px` (188 uses) and `14px` (157) are not on the `--np-space-*` scale (`assets/input.css:465-472`); the space tokens are almost unused (11 uses of `var(--np-space-2)` is the largest group). 163 distinct `padding` values.
- **LOW (team). Radii.** 26 distinct values from three tokens. `--np-radius` and `--np-radius-sm` are both 6px (`assets/input.css:457-458`). `var(--np-radius-md, 6px)` appears 9 times in `static/domains.css` (e.g. `:55, 115, 141`) and `var(--np-radius-lg, 8px)` 3 times (`assets/input.css:87, 111, 126`), but the real values are 8px and 12px, so the fallbacks document the wrong value. One-offs: 3px, 4px (8 uses), 7px.
- **MEDIUM (team). Breakpoints.** 23 distinct `@media` widths and 12 `@container` widths. The shell breakpoint, 760px, accounts for 35 of 84; the rest include 365, 370, 440, 520, 540, 560, 600, 640, 720, 820, 900, 920, 960, 1010, 1020, 1040, 1080, 1120, 1179/1180 and 1200px. Consequence: between about 600 and 1200px different parts of one page change layout at different widths. Fix: three named breakpoints plus container queries for components.
- **LOW (team). z-index.** 20 distinct literals from 1 to 200 with no tokens (e.g. `assets/input.css:2692` 40, `:2740` 200, `:6521` 100, `static/operations.css:87` 110). Fix: named layers (sticky, topbar, drawer, popover, toast).
- **Shadows are fine.** Three tokens plus focus and inset uses.
- **MEDIUM. Buttons have two systems, and the documented one lost.** `.np-btn*` is the spec's canonical family, but templates use it 18 times (11 secondary, 7 primary) against 276 `np-secondary-button`, 87 `np-icon-button`, 82 `np-secondary-link`, 42 `np-primary-link`, 34 `np-danger-button`. `np-btn-sm`, `-ghost`, `-danger`, `-lg`, `-icon` have no use at all. 171 of 537 `<button>` elements have no class and get the global primary look from the bare `button` rule. Fix: one `@button(...)` primitive, delete the losing family and stop styling bare `button`.
- **MEDIUM (team). Page and section headers: at least 10 patterns.** `pageHead` (24 calls, `workspace.templ:501`), 7 hand-written copies of its markup, `np-settings-focus-head` (19), `np-panel-title` (80), `np-property-head` (13), `np-section-heading` (5), `np-dns-template-head` (6), `np-attention-head`, `np-php-app-heading`, `np-git-heading`, `np-op-heading`, `np-domain-dns-head`, `np-domain-db-head` and more.
- **MEDIUM. Empty states: 23 class families.** `emptyState` (`workspace.templ:4650`) is called 19 times, but there are 45 bare `np-empty` paragraphs, 9 `np-empty-block`, 8 `np-empty-panel`, and one-offs for mail, git, DNS, databases, PHP, WordPress, usage and updates. Consequence: some empty screens explain the next step and others are a dead end.
- **MEDIUM. Status labels: five families.** `np-status-pill` (via `statusPill` 81 and `tonePill` 34 calls), `np-pill` (29), `np-contract-badge` (8), `np-tab-badge`, `np-plan-pill`, `np-preset-badge`. The spec asks for a dot or icon plus text; `np-pill` variants do not guarantee that.
- **MEDIUM. Messages: six families.** `np-notice` (32), `np-callout` (28), `np-error` (28), `np-inline-error` (7), `np-mail-notice` (6), plus feature-specific `*-error` classes.
- **LOW (team). Tabs: 11 class families** (`np-domain-tabs`, `np-php-app-tabs`, `np-plan-editor-tabs`, `np-mail-tabs`, `np-git-tabs`, `np-settings-tabs`, `np-dns-settings-tabs`, `np-subscription-tabs`, `np-plan-type-tabs`, `np-delivery-tabs`, `np-mail-protocol-tabs`), and about 20 toolbar and filter families. Tables are the best case: 50 of 53 use `np-table`. Dialogs: 68, all on `np-dialog`, with 25 class combinations.
- **What `design_system_test.go` enforces:** layer order and Tailwind version, retired colours, feature files wrapped in `@layer features`, no hex in templates or feature CSS, no shell selectors in feature CSS, every static `np-*` class defined, colour-scheme meta and early script, one `<h1>` on one page, selected empty states and dialog markup.
- **What slips past it:** literal font sizes and spacing, 11px text, new component families, dead CSS (it checks "used but undefined", never "defined but unused"), unlayered rules in `input.css` itself, `!important`, breakpoints, z-index, and any asset size budget.

### Inferences
- The tests protect the brand but not the system. Add three cheap guards: no literal `font-size`, an allowlist of component classes, and a size budget for `app.css` and `app.js`.

### Gaps
- Visual effect of these differences is the visual researcher's scope.

## 3. CSS health

### Takeaway
The layer architecture is sound in the feature files, but 76 unlayered rules in `input.css` silently override everything, and about 5% of the source is dead.

### Cited Findings
- `app.css`: 300,255 raw / 48,556 gzip / 38,713 brotli, built from an 8,678-line `assets/input.css` (319,812 bytes) plus four imported settings stylesheets.
- **MEDIUM. Unlayered rules beat every layer.** `assets/input.css:24-62` and others (76 rules) sit outside `@layer`, so they win over any layered rule regardless of specificity. `assets/input.css:27-28` forces `font-size: 14px` on every `label`, `input`, `select`, `textarea`, `button` and `p` inside `.np-routed`. Measured result: **62 layered `font-size` rules on those elements can never apply on workspace pages** (parser count; confirmed in Chrome for `.np-dialog-head p`, written as 13px and computed as 14px), e.g. `.np-dialog-head p` 13px (`:3377`), `.np-settings-service-group header p` 12px (`:3456`), `.np-v2-create-field input` 15px (`:90`). This also explains the long `:not(...)` chains at `:28` and `:30`. Consequence: developers edit a size and nothing changes; help text renders at body size. Fix: move these rules to `@layer base` with `:where()`, then delete the dead declarations.
- **LOW (team). Dead CSS.** 70 of 1,083 defined classes have no use; 134 rules (15,395 source bytes, about 5%) can never match. Clusters: old cards and plan grid (`np-card`, `np-card-grid`, `np-plan-card`, `np-plan-grid`), old meters (`np-meter*`, `np-cockpit-*`), an old task tray (`np-tasks`, `np-task-toast*`), old header (`np-header`, `np-logout`), `np-btn-*` variants. Example: `assets/input.css:4114-4186`.
- **Good. `!important` is restrained.** 39 declarations; 12 in `input.css`, almost all `[hidden] { display: none !important }`. `static/backups.css:57-59` (8) and `static/operations.css:107` (4) fight their own base rules.
- **LOW (team). Repeated selectors.** 31 selectors are declared more than once in the same media context, including `.np-dialog` (`:34, 3361`), `.np-routed` (`:26, 749, 2670`), `.np-php-runtime` (`:296, 7938`), `.np-login-panel` (`:1061, 3781`).
- **LOW (team). Dark tokens are written twice** (`assets/input.css:487-546` and the `prefers-color-scheme` copy at `:550-608`). The copy is complete apart from values that equal the light ones, but the two must be edited together. `shell-init.js` always sets `data-np-theme`, so the copy only matters without JavaScript.
- Tailwind is used almost only as a build tool: across all templates the only utility-style classes are `antialiased` (2) and `sr-only` (1).

### Inferences
- Remove dead rules and the unlayered block before any component consolidation; both make later edits predictable.

### Gaps
- Dead-CSS count is by class name. Rules that only mix live classes in combinations that never occur are not counted.

## 4. Accessibility (WCAG 2.2 AA)

### Takeaway
This is the strongest area: 141 axe runs found no contrast failures and no unnamed controls, and there are no duplicate ids or heading-level skips. The real gaps are the failed-login flow, form errors that are not tied to fields, focus hidden behind the sticky topbar (confirmed by keyboard test), one page that overflows sideways, and a handful of markup faults.

### Cited Findings
- **HIGH. A failed login leaves the login page.** `LoginPage(passkeyToken)` has no error parameter (`pages.templ:3`). A wrong password calls `http.Error(..., 401)` (`../http/login_security.go:531-536`), which is rendered as a full "Sign-in failed" error page (`../http/error_ui.go:268-275`) with "Go back" and "Return to" buttons. The error is not beside the form, and the user must take an extra step to get back; the server does not return the typed email, so it survives only if the browser restores it. Inferred: a password manager may read the page change as a successful sign-in. Lockout is worse: status 429 becomes "Too many requests. Wait a moment before trying this action again" (`../http/error_ui.go:289-290`), hiding the source text "Too many login attempts; try again later" and giving no duration. WCAG 3.3.1 and 3.3.3. The 2FA page already does this correctly (`pages.templ:60-62`, `../http/login_security.go:705`). Fix: re-render `LoginPage` with status 401, the email kept, a `role="alert"` message, `aria-invalid` and focus on the password field.
- **HIGH. Most form errors are not tied to their field.** Templates contain no `aria-invalid` and 13 `aria-describedby`. Server-side failures mostly go through `redirectFormError`, which puts one message in a cookie and shows it as a page notice after a redirect (`../http/server.go:3952-3971`), so the form is shown again without a field reference (304 `http.Error` and 82 `formFailure` call lines in `../http/`). Drawer and mail dialogs do restore non-secret values after a failure (`static/interaction.js`, `capture`/`restore`); ordinary page forms have no such step in this path. Field-level errors exist only for site policy (`app.js:4381-4430`), domain name (`static/domains.js:468`) and plan sync (`static/plan-sync.js:119`). WCAG 3.3.1, 3.3.3, and 3.3.7 where values must be retyped. Fix: extend the `showSitePolicyError` pattern into one shared helper and return `{field, error}` from every handler.
- **HIGH on phones, MEDIUM on desktop. Focus disappears behind the sticky topbar (WCAG 2.4.11, confirmed).** Test: 11 pages, Shift+Tab upwards from the bottom, counting stops where all five sampled points of the focused element were covered. **390px: 26 of 169 stops fully hidden (15%), 10 more partly. 1440px: 6 of 195 fully hidden, 5 partly.** Examples: "Add website", "Add customer" and "Tools & Settings" on the dashboard at 1440 sit at top 0 under the bar. The topbar is 56px on desktop but **113px on phones** (13% of an 844px screen), because it wraps to two rows (`assets/input.css:3657-3670`).
- **MEDIUM. The skip link lands under the topbar (confirmed).** After using "Skip to main content", the next Tab stop was fully hidden on 1 of 5 pages at 1440 and 3 of 5 at 390 (website DNS, subscription settings, capacity). `#main-content` has no scroll margin (`workspace.templ:54`).
- Cause of both: `scroll-padding` appears nowhere in the CSS; only chosen anchors have `scroll-margin-top`, with differing values from 76 to 132px (`static/settings.css:16, 31, 55, 123`; `assets/input.css:202, 8510, 8535, 8600`). Fix: a `--np-topbar-h` token set per breakpoint, `html { scroll-padding-top: calc(var(--np-topbar-h) + 12px); scroll-padding-bottom: 80px }` for the sticky save bars, then delete the individual margins.
- **MEDIUM. The subscriptions page scrolls sideways on tablets (WCAG 1.4.10 risk, confirmed).** Page overflow of 151px at 780px wide, falling to 11px at 920px; none at 760px and below or from 940px. The sidebar and content slide off screen. Cause: the closed "Bulk actions" panel is still laid out and spills to the right; it is absolutely positioned with a four-column grid (`assets/input.css:5144-5159`). Fix: hide the panel unless `[open]`, and let its grid wrap. Separately, the table is scrolled inside its own wrapper up to about 1,060px because of `min-width: 760px` (`assets/input.css:4809`), so Status and Actions start off screen with no cue. No other page overflowed (81 of 83 renders clean; the two that failed are this page with short and long names) at 320, 390, 768, 800, 1024 or 1280px, including with long names.
- **MEDIUM. Interactive elements nested inside `<summary>` (4.1.2).** Website cards put links and buttons inside `<summary class="np-domain-card-head">` (`domain_inventory.templ:68`); axe `nested-interactive`, 2 nodes on the websites list in all modes. Consequence: screen readers announce one toggle and may hide the inner controls. Fix: a card header with a separate disclosure button.
- **MEDIUM. Invalid description lists (1.3.1).** The subscription properties rail wraps `<dt>/<dd>` in an extra `<div>` inside `np-prop-row` (`workspace.templ:2845` onward, e.g. `:2857-2866`), so the label and value are not associated; axe `dlitem` 54 nodes and `definition-list` 33 across 9 subscription tabs. The databases and backups summaries have `<small>` as a sibling of `<dt>` (`workspace.templ:2344, 2423`).
- **LOW. One target under 24px (2.5.8).** The `⌘K` button in the topbar is 32.5 x 22px on desktop (`assets/input.css:7254-7273`), on 45 of 47 pages. It is 44px on mobile. Fix: `min-height: 24px`.
- **LOW. Landmarks not unique.** Settings focus pages nest two regions with the same name (`tools-*`, 5 pages) and subscription pages have a `<nav>` with no label (4 pages).
- **LOW. Table names.** 53 tables: all 265 `<th>` have `scope`, but only 10 tables have `aria-label`/`aria-labelledby` and 2 a `<caption>`. Not a WCAG failure when a heading precedes the table, but table lists in screen readers are unnamed.
- **LOW. The code editor textarea has no label** (`workspace.templ:2101`). It is the only unnamed visible control out of 499 checked. (Two unlabelled file inputs at `:1966-1967` sit in a `hidden` form driven by labelled buttons, so they are not a fault.)
- **LOW. Tabs follow two models.** DNS settings and mail client declare `role="tab"` in markup, git adds it in script (`static/git.js:97-100`); all have arrow, Home and End keys (`static/git.js:100`, `static/mail.js:66-67`, `app.js:483-488`). Other tab bars are links with `aria-current`, which is also valid. `dns_template.templ:21-24` renders `role="tab"` without `aria-selected` until script runs.
- **LOW. Authenticated 2FA disable form lacks autofill hints.** `workspace.templ:4733-4734` omit `autocomplete="one-time-code"`, unlike `:4720` and `:4728`.
- **Good: accessible authentication (3.3.8).** Login has `autocomplete="username"` and `current-password`, 2FA has `one-time-code` with `inputmode="numeric"` (`pages.templ:23-24, 67`), no paste blocking was found, and passkeys and recovery codes are offered. New-password fields use `autocomplete="new-password"`.
- **Good: focus and keyboard.** One dialog controller for all dialogs with focus-in, focus return, nesting and safe default focus on Cancel (`static/interaction.js:4-96`); all 68 dialogs have accessible names; navigation moves focus to the new `<h1>` (`static/navigation.js:763-768`); skip link; `inert` background for the mobile drawer; combobox with `aria-activedescendant` in the command palette (`static/command-palette.js:353-388`).
- **Good: announcements.** Toasts use separate polite and assertive live regions, stay for errors, and pause on hover and focus (`static/toast.js:27-110`); 39 `aria-live`, 79 `role="status"`, 44 `role="alert"` in templates.
- **Good: motion and forced colours.** 7 `prefers-reduced-motion` blocks and 2 `forced-colors` blocks. LOW gap: the file-upload bar and drawer sidebar transition have no reduced-motion rule (`assets/input.css:1572, 1640`), and `forced-colors` does not cover meters, which are pure background colour.
- **Good: structure.** On 53 workspace and sign-in pages: one visible `<h1>` each, no skipped heading levels, no duplicate ids. The two reseller palettes (plum, ocean) passed axe contrast on four pages in both themes; the existing research did not cover them.
- **Contrast, recomputed. No text pair fails.** New pairs checked:

| Pair | Light | Dark | Needed |
|---|---|---|---|
| Placeholder on input (`assets/input.css:849`) | 5.60 | 6.24 (5.24 in dialogs) | 4.5 |
| Disabled button text (`:4456`) | 4.78 | 6.32 | exempt |
| Table header text on tint | 5.12 | 5.70 | 4.5 |
| Muted text on row hover | 5.29 | 6.45 | 4.5 |
| Badges on surface / hover (dark, worst) | - | 7.99 / 6.24 | 4.5 |
| Link on row hover | 6.12 | 4.98 | 4.5 |
| Default meter fill vs track (`:5024`) | 4.82 | **2.72** | 3.0 |
| Meter track vs card | **1.18** | **1.16** | 3.0 |
| Card border vs card | 1.31 | 1.35 | none |
| Raw green / amber dot vs card | **2.37 / 2.15** | 7.60 / 8.39 | 3.0 if the only cue |

- **LOW. Meters.** In dark mode the normal fill falls below 3:1 against its track, and the empty part of the track is almost invisible in both themes, so "how full" is hard to judge. The numbers are printed beside the bar and the bar is `aria-hidden` (`pages.templ:113`), so this is not a WCAG failure. Fix: use `--np-primary-ink` for the fill in dark mode and `--np-border-control` for a track outline.

### Inferences
- Fixing login errors and shared field errors would close most of the remaining WCAG risk.

### Gaps
- No screen reader was run. axe finds roughly a third to a half of WCAG problems. The fixture has few rows. Axe ran at 390px in light only, and pages that need live service data (service lists, update tables) were tested in their loading or error state.

## 5. Template and script structure

### Takeaway
Three files hold most of the UI, and markup is copied rather than composed. That is the root cause of the component drift in section 2.

### Cited Findings
- **MEDIUM (team).** `workspace.templ` is 384,073 bytes, 4,751 lines, 148 templates; its generated Go file is 1,752,878 bytes. 116 lines are longer than 400 characters and the longest is 3,016, so diffs and reviews are hard. It mixes the shell (`:17-370`), dashboard, websites, DNS (`:2106`), databases, PHP and WordPress apps (`:1224-1932`), files (`:1934-2105`), subscriptions (`:2552-3730`) and plans (`:3994-4532`).
- **MEDIUM (team).** `static/app.js` is 310,447 bytes, 6,046 lines, one closure with 143 top-level functions; `helpers.go` is 92,790 bytes, 3,398 lines, with a `WorkspaceView` of about 110 fields shared by every route (`helpers.go:61-171`).
- **MEDIUM (team). Few primitives.** `ui_primitives.templ` has three (`backLink`, `subpageBar`, `tagDisclosure`). Others live in `workspace.templ`: `icon` (`:311`), `statusPill` (`:315`), `tonePill` (`:317`), `pageHead` (`:501`), `pageSectionHead` (`:1636`), `noticeBanner` (`:4596`, 1 call), `emptyState` (`:4650`).

### Inferences
- Suggested split, by route and with no behaviour change: `shell.templ`, `dashboard.templ`, `site_*.templ` (overview, php, wordpress, files, dns, databases), `subscriptions.templ`, `plans.templ`, `customers.templ`, `resellers.templ`; the same for `app.js`, which then allows per-route loading.
- Primitives to add first, by repetition: button (537), panel with title (137 / 80), dialog with head and actions (68), data table with name and empty state (53), field with label, help and error (499 controls), notice (about 100), page header, empty state, status pill, meter, tabs.

### Gaps
- No timing of build or edit speed was taken.

## 6. Server-rendered navigation

### Takeaway
Well built. Keep it.

### Cited Findings
- **Good.** Progress bar after 120 ms and a route-shaped skeleton after 300 ms, with `aria-busy` and `inert` (`static/navigation.js:364-396`); scroll restored per history entry (`:237-297`); focus to notice, invalid field or `<h1>` and title announced (`:763-768`); failure shows an alert with Retry and "Open normally" (`:324-333`); 401 goes to login; hover prefetch with cache; dirty-form guard; view transitions disabled for reduced motion; kill switch.
- **LOW.** The failure message is the same for offline, timeout (30 s, `static/interaction.js`) and server error: "Couldn't load this page."
- **LOW.** Focus moves to the `<h1>` and the title is also announced through a live region, so screen readers may say the page name twice.

### Gaps
- Tested by reading code and existing unit tests, not against a live server.

## 7. Loading, empty, error and stale states

### Takeaway
Page navigation has a good shared loading pattern and async failures are nearly always reported. What is missing is one shared component for each state: the wording, look, retry control and announcement differ from screen to screen.

### Cited Findings
- **Good.** Every async table found replaces its loading text on failure instead of hanging: journal (`app.js:1932`), jails (`:2244, 2366`), server backups (`:2548-2549`), mail queue (`:2828-2832`, with separate copy for 503/504), mail logs (`:2898`), databases (`:3136`), service inventory (`:1618-1621`). Requests carry sequence numbers and abort signals so late replies do not overwrite newer ones (`:1893-1904`). Pollers pause in hidden tabs and while a dialog or unsaved form is open (`:2914, 2998, 3277, 5907`; `static/backups.js:68, 100`). Partial-success wording is careful ("The operation was accepted, but the list could not refresh... do not submit again", `:3072`).
- **MEDIUM. In-page loading is a plain text row.** At least 10 tables render "Loading ..." in one cell (`settings_data.templ:43, 52, 94, 182, 208, 222, 333`; `settings_server.templ:158, 231`; `domain_inventory.templ:125`). No skeleton, no reserved height, so content jumps when data arrives. `aria-busy` appears in only one template (`dns_template.templ:239`).
- **MEDIUM. Failed tables offer no Retry in place and are mostly silent.** `replaceTableWithMessage` (`app.js:2763-2772`) writes plain text into a cell with no role, styling or button. Users must find a separate refresh control or reload. Navigation errors, by contrast, have Retry and `role="alert"` (`static/navigation.js:324-333`).
- **MEDIUM. The same "unavailable" condition has at least five looks:** `np-gate is-blocked` (`workspace.templ:984, 1067, 1159, 1173, 1188, 1226, 1589`), `np-notice role="alert"` (`account_security.templ:14`, `settings_directory.templ:53`), `np-notice role="status"` (`components.templ:19`, `site_malware.templ:19`), `np-empty` (`workspace.templ:460`), plain `<p role="status">` (`operations.templ:22`, `usage_trend.templ:8`) or a status pill (`web_statistics.templ:57`). The `np-gate` ones ("Access policy is unavailable.") mostly have no role, no reason and no next step.
- **MEDIUM. Bare empty states remain:** 43 lines with `class="np-empty"` alone, 28 of them in `workspace.templ`, against 19 `emptyState` calls. The comment above `emptyState` (`workspace.templ:4647-4649`) says it exists to replace exactly these.
- **LOW. Freshness is shown on some screens only.** "Checked/Last checked" appears on components (`components.templ:12`), Activity and dashboard issues (`operations.templ:24, 42`; `workspace.templ:621`), service inventory (`app.js:1376, 1393`) and updates (`:1972`). Usage meters, website cards, certificates and backups lists have no "as of" time in the templates searched.
- **LOW. No offline handling.** `navigator.onLine` and `offline` events are not used anywhere.
- Fix: four primitives, `@loadingRows(cols, n)`, `@emptyState`, `@unavailable(title, reason, action)` and `@asOf(time)`, plus one JS helper `setTableState(target, "loading" | "empty" | "error", {message, retry})` replacing `replaceTableWithMessage`.

### Inferences
- `np-gate` panels are the best first target: seven near-identical dead ends in one file.

### Gaps
- Not observed against a live server; states come from code and static renders.

## 8. Localisation and formatting

### Takeaway
There is no translation path, dates use at least eight formats and mix UTC with local time, and money is hardcoded in US dollars.

### Cited Findings
- **MEDIUM. Server dates use many formats, always UTC and often not labelled as such:** `2006-01-02 15:04` (`helpers.go:2460-2471`), `2006-01-02` (`helpers.go:2441`), `2 Jan 2006` (`subscription_detail.go:580`, `notification_views.go:24`), `2 Jan, 15:04` (`subscription_detail.go:588`), `02 Jan 2006 15:04:05 UTC` (`domain_workspace.templ:100`), `2 Jan 2006 at 15:04 UTC` (`extensions.templ:50, 122`), `02 Jan 15:04` (`usage_trend.templ:20`), `15:04` alone (`attention.go:629-631`).
- **MEDIUM. Scripts show local time beside server UTC.** `app.js:1376, 1393, 1912, 1972, 2809, 2883` and `static/operations.js:742` use `toLocaleString()`, while `app.js:2446` prints UTC. For an operator in a zone hours from UTC, a journal line and an Activity row for the same event show different times with no zone on either.
- **MEDIUM. Plan prices are always US dollars per month.** `fmt.Sprintf("$%.2f / mo", ...)` (`helpers.go:3325-3330`), shown in subscription onboarding (`workspace.templ:3837, 3920`). There is no currency setting. The editor asks for "Reference price, cents" as a whole number (`workspace.templ:4320`), so 12.50 must be typed as 1250. Fix: a server currency setting, a decimal input, and one formatter.
- **LOW. Byte sizes have five formatters and two unit names.** `formatBytes` in Go (`helpers.go:2481-2499`), `formatBytes` (`app.js:1365`), `size` (`app.js:5101`), `formatPulseBytes` (`app.js:5492`) and an inline one (`app.js:2525`). All divide by 1024, but some print `MB`/`GB` and others `MiB`, with different rounding, so one database can read "12 MB" on one screen and "12.40 MiB" on another. The statistics tab truncates to whole MB (`workspace.templ:1209`), so anything under 1 MB shows 0.
- **LOW now, costly later. No translation path.** About 3,300 literal text nodes (13,200 words) sit directly in templates, plus strings in Go helpers and 640 KB of JavaScript. No catalogue, no `Accept-Language` use, `lang="en"` fixed in every document (`workspace.templ:20`, `pages.templ:5, 44`), and 39 hand-written English plurals. Reseller branding exists, but language does not.
- **LOW. Right-to-left is not prepared:** 82 physical left/right declarations in `input.css` against 10 logical ones.
- Fix: one `@timestamp(t)` primitive that outputs `<time datetime>` with a labelled UTC fallback, and one script that converts to the viewer's zone and shows the zone. If other languages are planned, route new strings through a small `T(ctx, key)` helper when primitives are extracted, rather than converting everything at once.

### Inferences
- Time and currency matter most to resellers and customers outside the US; both are small, contained fixes.

### Gaps
- Whether translation is wanted is a product decision not recorded in the docs read.

## 9. Already done well: do not recommend these as new

- Colour tokens with zero leaks, light, dark and system themes without a flash (`static/shell-init.js`), two reseller palettes that pass contrast.
- Cascade layers with tests, one shell, one icon sprite (10,917 bytes), native dialogs with one focus controller.
- Password manager support, one-time-code autofill, passkeys, recovery codes.
- Fast fragment navigation with skeleton, scroll and focus restoration, Retry, prefetch and dirty-form protection.
- Command palette with correct combobox semantics; accessible toasts that pause and keep errors.
- Tables with scoped headers that become cards on phones; no page overflow on any screen except Subscriptions, 320 to 1280px.
- 44px touch targets on phones; reduced-motion and forced-colours support.
- Ace editor loaded only when editing a file. Layout shift is effectively zero.
- Careful wording when an action was accepted but its result is unknown.

## 10. Suggested order

1. Hashed asset URLs, `Cache-Control: immutable`, pre-compressed brotli and gzip (`assets.go`). Biggest gain, no template redesign.
2. Failed login stays on the login page with the email kept.
3. `scroll-padding` from a topbar-height token; subscriptions bulk panel hidden when closed.
4. Shared field-error helper and response shape for all forms.
5. Move the unlayered block at `assets/input.css:24-62` into `@layer base`; delete 134 dead rules.
6. Font subset and preload; small auth bundle.
7. Primitives: button, notice, unavailable, loading rows, empty state, timestamp, bytes, money. Then split `workspace.templ` and `app.js` by route.
8. Guards in `design_system_test.go`: literal font sizes, dead classes, component allowlist, asset size budget.
