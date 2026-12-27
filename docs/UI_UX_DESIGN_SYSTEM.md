# Nakpanel UI & UX Design System

This is the **single authoritative UI/UX specification** for Nakpanel, branded to match `nakroteck.net` and built on **Tailwind CSS `v4.3.5`**. Every contributor and AI agent modifying templates, stylesheets, or client scripts MUST follow these rules.

For the underlying brand extraction, contrast proof, and divergence audit, see [UI_UX_RESEARCH.md](UI_UX_RESEARCH.md).

---

## 1. Non-Negotiable Architecture Rules

1. **One Authenticated Shell**: Every authenticated page—including `/account/2fa` (with inline reauthentication)—renders inside `RoutedDashboardPage` (`internal/control/web/workspace.templ`). Never create alternative shells or reintroduce `/?legacy=1`; the legacy `DashboardPage` and standalone `AdminerPage` have been retired.
2. **One Auth/System Shell**: Pre-auth pages (`/login`, `/login/2fa`) and HTTP error pages (`internal/control/http/error_ui.go`) share the Nakroteck dark-plum backdrop (`.np-auth`) and elevated card surface. They load only `signin.css` and `signin.js`, never the panel bundle, and MUST include `<meta name="color-scheme" content="light dark">` and `shell-init.js`.
3. **Strict CSS Cascade Layers**: `internal/control/web/assets/tokens.css` declares the order for both stylesheets:
   ```css
   @layer theme, base, components, features, touch, utilities;
   ```
   - No rule sits outside a layer. `shared.css` holds what the panel and the sign-in page share: the button and the message.
   - `touch` holds the 44px phone targets, in one place. Do not repeat them in a component.
   - Feature stylesheets (`domains.css`, `mail.css`, `git.css`, `backups.css`, `operations.css`) MUST wrap all rules in `@layer features { ... }`.
   - Feature stylesheets MUST **NEVER** target global shell selectors (`.np-routed-side`, `.np-routed-top`, `.np-routed-layout`, `.np-routed-content`, `.np-sidebar-toggle`, `.np-theme-toggle`, `.np-top-primary`, `.np-top-secondary`, `.np-icon`, `.np-icon-button`, or bare `body`).
   - Do **NOT** use route-level body classes to alter sidebar width, topbar height, global font size, or button dimensions.
4. **Zero Hardcoded Colors Outside `:root`**: All component and feature CSS MUST reference `--np-*` tokens. Never introduce raw hex colors (and never reintroduce retired cobalt/amber colors `#2563eb`, `#1d4ed8`, `#3b82f6`, `#4f8cff`, `#172033`, `#e09a27`, `#d99322`).
5. **Unified Icon Sprite**: All UI icons come from `internal/control/web/static/icons.svg` (`60` Lucide symbols, including `lock`, `panel-left-close`, `panel-left-open`, `briefcase`, `log-out`) via `@icon("...")` using `stroke="currentColor"`, `viewBox="0 0 24 24"`, `stroke-width="1.5"`. Do not embed standalone fixed-color `<img src="...svg">` icons.

---

## 2. Nakroteck Color Tokens (`:root` & `:root[data-np-theme="dark"]`)

### 2.1 Light Theme (Default)

| Token | Value | Usage |
| :--- | :--- | :--- |
| `--np-bg`, `--np-canvas` | `#f8f6fa` | Page canvas |
| `--np-surface` | `#ffffff` | Cards, panels, tables, topbar |
| `--np-surface-2` | `#f8f3fb` | Table header tint, summary strips, inset blocks |
| `--np-surface-elevated` | `#ffffff` | Dialogs, popovers, dropdown menus |
| `--np-hover` | `#f1e9f6` | Row and menu item hover |
| `--np-ink` | `#261b31` | Headings and primary text |
| `--np-ink-soft` | `#3d3149` | Table cells and secondary body text |
| `--np-muted` | `#665d6d` | Descriptions, metadata, captions |
| `--np-faint` | `#6e6477` | Quiet kickers, table column headers, timestamps |
| `--np-border` | `#e4dfe8` | Card and section borders |
| `--np-border-soft` | `#efeaf3` | Subtle row dividers |
| `--np-border-control` | `#92879d` | Inputs, selects, checkboxes (WCAG 1.4.11 >= 3:1) |
| `--np-side` | `#1a1a2e` | Unified Deep Space Navy-Plum sidebar |
| `--np-side-2` | `#2b1d3d` | Sidebar hover & active item fill |
| `--np-side-accent` | `#d47dd0` | 3px active navigation bar |
| `--np-side-text` | `#e8e1ef` | Active/primary sidebar text |
| `--np-side-muted` | `#b4a9c4` | Inactive sidebar links & section labels |
| `--np-primary` | `#a6389e` | Primary CTA buttons, active tabs, focus rings |
| `--np-primary-dark` | `#6503a6` | Primary button hover & accent ink on soft tint |
| `--np-primary-ink` | `#8f2d88` | Inline links & text buttons on light surfaces |
| `--np-primary-soft` | `#f8f3fb` | Active pills, selected states, informational callouts |
| `--np-ok` / `-bg` / `-border` / `-ink` | `#22c15e` / `#e9f9ef` / `#a7f0c2` / `#15803d` | Healthy, active, SSL secured |
| `--np-pend` / `-bg` / `-border` / `-ink` | `#f59e0b` / `#fff5df` / `#fde68a` / `#8a4b08` | Warning, pending, expiring |
| `--np-run` / `-bg` / `-border` / `-ink` | `#066aab` / `#eff6ff` / `#bfdbfe` / `#066aab` | Running tasks, informational status |
| `--np-fail` / `-bg` / `-border` / `-ink` | `#d63637` / `#fef2f2` / `#fecaca` / `#b42318` | Failed, critical, destructive |
| `--np-susp` / `-bg` / `-border` / `-ink` | `#665d6d` / `#f3f0f6` / `#d8d0e0` / `#4a4152` | Suspended, neutral, inactive |
| `--np-danger` | `#b42318` | Destructive buttons and inline error text |
| `--np-focus` | `0 0 0 3px rgba(166, 56, 158, 0.24)` | Keyboard focus ring |

### 2.2 Dark Theme (`:root[data-np-theme="dark"]`)

| Token | Value | Usage |
| :--- | :--- | :--- |
| `--np-bg`, `--np-canvas` | `#110c1a` | Midnight-plum canvas |
| `--np-surface` | `#1a1326` | Cards, panels, tables, topbar |
| `--np-surface-2` | `#241a35` | Table headers, summary strips, code blocks |
| `--np-surface-elevated` | `#2c2040` | Dialogs, popovers, dropdown menus |
| `--np-hover` | `#35264d` | Row and menu item hover |
| `--np-ink` | `#f2edf7` | Headings and primary text |
| `--np-ink-soft` | `#dad1e6` | Table cells and secondary body text |
| `--np-muted` | `#b8aec6` | Descriptions, metadata, captions |
| `--np-faint` | `#9f93af` | Quiet kickers, table headers, timestamps |
| `--np-border` | `#35294a` | Card and section borders |
| `--np-border-soft` | `#291f3b` | Subtle row dividers |
| `--np-border-control` | `#7f7299` | Inputs, selects, checkboxes (WCAG 1.4.11 >= 3:1) |
| `--np-side` | `#140e20` | Deep plum sidebar |
| `--np-side-2` | `#35143d` | Sidebar hover & active item fill |
| `--np-side-accent` | `#c060b8` | 3px active navigation bar |
| `--np-side-text` | `#ede7f4` | Active/primary sidebar text |
| `--np-side-muted` | `#a99db9` | Inactive sidebar links & section labels |
| `--np-primary` | `#a6389e` | Primary CTA fill (with `#ffffff` text) |
| `--np-primary-dark` | `#8f2d88` | Primary button hover in dark mode (`7.24:1` AAA with `#ffffff`) |
| `--np-primary-ink` | `#d47dd0` | Inline links, active tabs, text accents on dark surfaces |
| `--np-primary-soft` | `rgba(166, 56, 158, 0.20)` | Active pills, selected states, callouts |
| `--np-ok` / `-bg` / `-border` / `-ink` | `#22c15e` / `rgba(34, 193, 94, 0.14)` / `rgba(94, 229, 142, 0.30)` / `#5ee58e` | Healthy / active |
| `--np-pend` / `-bg` / `-border` / `-ink` | `#f59e0b` / `rgba(245, 158, 11, 0.15)` / `rgba(252, 211, 77, 0.30)` / `#fcd34d` | Warning / pending |
| `--np-run` / `-bg` / `-border` / `-ink` | `#38bdf8` / `rgba(6, 106, 171, 0.22)` / `rgba(124, 196, 250, 0.32)` / `#7cc4fa` | Running / info |
| `--np-fail` / `-bg` / `-border` / `-ink` | `#f87171` / `rgba(214, 54, 55, 0.16)` / `rgba(252, 165, 165, 0.32)` / `#fca5a5` | Failed / critical |
| `--np-susp` / `-bg` / `-border` / `-ink` | `#a99db9` / `rgba(169, 157, 185, 0.14)` / `rgba(169, 157, 185, 0.26)` / `#d1c9dd` | Suspended / neutral |
| `--np-danger` | `#f87171` | Destructive buttons and inline error text |
| `--np-focus` | `0 0 0 3px rgba(192, 96, 184, 0.32)` | Keyboard focus ring |

---

## 3. Shell, Sidebar & Topbar Contract

### 3.0 Files, Scripts & Assets

- **Templates by area**: `workspace.templ` holds the shell and the route switch. Each area has its own file, such as `website.templ`, `website_php.templ`, `customer.templ`, `subscription.templ`, `plans.templ` and `files.templ`.
- **Scripts by area**: `shellScripts` in `page_scripts.go` run on every page. Every other script loads only where it is used. A template names its scripts on its first line with `{{ useScripts(ctx, "lists.js") }}`, dependencies first. The router loads missing scripts before it swaps the page, because `<script>` tags in a swapped page do not run.
- **Shared script helpers**: area scripts take dialogs, busy states, refusals and mounting from `window.NakpanelUI.kit`, and dates and sizes from `window.NakpanelUI.format`. Start each one with `kit.start(mount)`.
- **Asset addresses**: always use `AssetURL("name")`. It adds a content hash, so browsers keep files until they change. After an update, an open tab reloads in full on its next click.
- **Size budgets** (compressed, checked by `TestFilesStayWithinTheirSizeBudget`): 76 KB for the shell scripts together, 19 KB for any one script, 60 KB for the panel styles, and 1,100 lines for a template.

### 3.1 Layout Geometry
- **Desktop (`> 760px`)**: CSS grid `grid-template-columns: var(--np-side-current-w, var(--np-sidebar-w)) minmax(0, 1fr)`, where `--np-sidebar-w: 248px` and `--np-sidebar-rail-w: 64px`.
- **Content Area (`.np-routed-content`)**: `max-width: 1420px; padding: 24px 32px 48px;` on desktop, `padding: 16px 16px 32px;` on mobile (`<= 760px`).
- **Topbar (`.np-routed-top`)**: `min-height: 56px` across **every route**, sticky at top. It holds the one search, Tasks, Notifications and the theme button. On mobile (`<= 760px`) it stays on one row: menu, search, Tasks and Notifications. The theme button moves into the drawer.

### 3.2 Sidebar Scope, Rail & Drawer Contract
- **4-Zone Pinned Flex Layout**: `.np-routed-side` uses a `flex-direction: column` layout with pinned header (`.np-side-brand`), scope/support strip, independently scrollable navigation (`<nav class="np-routed-nav">`), and pinned footer (`.np-side-footer`).
- **Brand Header**: Nakroteck gradient `n` mark (`32×32px`, `border-radius: 7px`) + `nakpanel` + hostname + desktop collapse toggle (`panel-left-close` / `panel-left-open`, keyboard shortcut `[`) + `44×44px` mobile close (`×`) button on `<= 760px`.
- **Explicit Scope & Live Health Indicator**:
  - Normal sessions render `.np-side-scope` with a role scope pill (`Provider`, `Reseller`, or `Customer`) paired with a clickable live server health pill (`.np-side-health` linking to `/activity`).
  - When an Admin enters **Support View** (`SupportCustomerID > 0`), `.np-side-support` displays an inline impersonation banner + Exit button in expanded/mobile views, and a compact `.np-side-support-rail-btn` pill with tooltip in collapsed `64px` rail mode so impersonation status is never hidden.
- **Collapsed Rail (`64px`, `> 760px`)**: Displays live health overlay dot on `.np-brand-mark`, `1px` section dividers between `.np-nav-group` blocks, screen-reader-accessible `.np-nav-label` text, and instant `[data-np-tooltip]` labels on `:hover` and `:focus-visible`.
- **Mobile Drawer (`<= 760px`)**: Includes the search button, the theme button, `44×44px` close/nav/footer touch targets, `Escape` & scrim dismissal, background `inert` locking on `.np-routed-main`, and focus transfer/restoration to `[data-np-menu]`.
- **Role Menus & Active Indicator**:
  - Active links use `--np-side-active` tint, `--np-side-accent` icon tint, and a rounded `::before` `3px` left bar.
  - **Admin** (`RoleAdmin`, `SupportCustomerID == 0`): `Home` | *Hosting services*: `Customers` (`users`), `Resellers` (`briefcase`), `Websites` (`globe`), `Subscriptions` (`card`), `Service plans` (`layers`) | *Server management*: `Activity` (`activity`), `Tools & Settings` (`settings`)
  - **Reseller** (`RoleReseller`, `SupportCustomerID == 0`): `Home` | *Hosting services*: `Customers` (`users`), `Websites` (`globe`), `Databases` (`database`), `Backups` (`archive`), `Subscriptions` (`card`), `Service plans` (`layers`) | *Account*: `Activity` (`activity`), `My resources` (`chart`)
  - **Client or Support View** (`RoleClient` or `SupportCustomerID > 0`): `Home` | *Hosting services*: `Websites` (`globe`), `Databases` (`database`), `Mail` (`mail`), `Backups` (`archive`), `Activity` (`activity`) | *Account*: `Account & usage` (`card`)
  - Footer uses `@icon("lock")` for `/account/2fa` and `@icon("log-out")` for Sign out.

---

## 4. Typography, Controls & Component Grammar

- **Type Scale (`--np-text-*`)**:
  - Font family: `Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif` (monospace for paths, logs, tokens, DNS/code).
  - Numeric alignment: `font-variant-numeric: tabular-nums` on timestamps, counts, quotas, and meters.
  - Base body & controls (`--np-text-body`): `14px` / `1.5` (`--np-ink`).
  - `<h1>` page title (`--np-text-page`): `22px`, `font-weight: 600`, `line-height: 1.25`, `letter-spacing: -0.02em`.
  - `<h2>` section/panel title (`--np-text-section`): `16px`, `font-weight: 600`.
  - `<h3>` sub-heading / card title (`--np-text-card`): `14px`, `font-weight: 600`.
  - Dense table cells, back links & helper copy (`--np-text-secondary`): `13px` (`--np-ink-soft` / `--np-muted`).
  - Kickers, table headers (`<th>`), tags & badges (`--np-text-label`): `12px` (`--np-faint` / `--np-muted`). Nothing is smaller.
  - A `font-size` always uses one of these tokens (`TestTextSizesComeFromTheScale`).
- **Control Sizing & Radii**:
  - Desktop controls (inputs, selects, `.np-btn`): `min-height: var(--np-control-h)`, `36px`. Back links use `--np-control-h-sm`, `32px`.
  - Mobile (`<= 760px`) interactive targets: `min-height: 44px; min-width: 44px;` for buttons, `.np-back-link`, nav items, icon buttons, and close triggers.
  - Radii: `--np-radius-sm: 6px` (inputs, buttons, back links, tags, nav items), `--np-radius-md: 8px` (cards, panels, tables), `--np-radius-lg: 12px` (dialogs, auth panels), `9999px` (pills).
- **Shared Templ UI Primitives (`internal/control/web/ui_primitives.templ`)**:
  - `@backLink(href, label)` & `@subpageBar(href, label, trail)`: Canonical inline-flex back navigation pill (`@icon("arrow-left")`) paired with a single subpage `<h1>` (never stack `Tools & Settings` `<h1>` above a focus subpage `<h1>`).
  - `@tagDisclosure(summary, tags)`: Collapsible disclosure (`<details class="np-tag-disclosure">`) for dense capability/extension lists rendered as `.np-tag` monospace chips.
  - `@pageHead(kicker, title, description)`: the one page header, with the page's actions as children on the right. Add `@subpageBar` above it on an inner page.
  - `@emptyState(icon, title, detail)`: the one empty state. Say what belongs here and give the button that adds the first one. A short line inside a panel uses `.np-empty`.
  - `@statusPill(state)` and `@tonePill(label, tone)`: the one status pill. `stateLabel` turns stored words into sentence-case ones.
  - `@passwordConfirmField(view)`, `@technicalDetails(output, open)`, `@failureNote(kind, raw, view)`: see 4.2 and 4.3.
  - `@exactTime(value)` and `@timeAgo(value)`: see 4.4.
- **Buttons**: every button carries `.np-btn` and one tone: `-primary`, `-secondary` or `-danger`. An icon alone uses `.np-icon-button` with an `aria-label`. One primary button per view. A plain `<button>` has no look of its own.
- **Messages**: `.np-notice` is the one message block. It is neutral until it opts in to a tone: `-ok`, `-pend` or `-fail`.
- **Class checks**: every static `np-*` class in a template needs a style (`TestAllTemplateNPClassesHaveCSSDefinitions`), and every styled class needs a use (`TestStylesDefineNoUnusedClasses`).
- **Status Pills**: Never rely on color alone. Pair a dot or icon with clear status text (`Active`, `Pending`, `Failed`, `Suspended`) and an explicit border for Forced Colors Mode. A list shows a pill only for what is unusual or being waited for.
- **Tabs**: `.np-tabs` is the one tab row. It scrolls sideways and never wraps, with a `3px` bottom border on the active item (`aria-current="page"` or `aria-selected="true"`). Tabs are links with real addresses.
- **Tables**: Semantic `<table>`, `<thead>`, `<th scope="col">`, `<td>` with `data-label="..."` for `@container` / `<= 760px` stacked mobile cards. A message inside a cell spans the card.
- **Dialogs**: Native `<dialog>` opened with `showModal()`, centred, with `.np-dialog-head`, `.np-dialog-body` and `.np-dialog-foot`. Long forms use `.np-drawer`. Set `aria-labelledby`, keep the head and foot in view, and put `autofocus` on the safe Cancel button of a destructive confirmation.

- **Allowances**: `usageTone` colours every meter the same way: `is-near`, `is-full`, `is-over`. Write counts as "3 of 5".

### 4.1 Lists

`lists.templ` and `static/lists.js` are the one list kit. `@listToolbar` has search, filters, the count and CSV export. `@listSort` makes a heading sortable, `@listFoot` ends the list and `@bulkBar` appears once a row is chosen. Search, filters, sort and page live in the address. Names link to the record, and the row menu holds the rest. A customer's Mail page is the list of their domains with mail, and mailboxes open from the domain. Providers open mail from the website.

### 4.2 Forms & Errors

- Return `*types.InputError{Field, Message}` when a person can correct the form, or use `fieldFailure`. `formError` shows its message beside the field and keeps what was typed. Other causes are logged and never shown.
- With `X-Nakpanel-Fragment: main` a refusal is JSON `{error, field}` with status 400 or above. Without it, it is a redirect back. Scripts read it with `ui.forms.readFailure` and show it with `ui.forms.showError`.
- Ask for the password with `@passwordConfirmField` only before a sensitive action. Show a generated password once and give a copy button.
- Forms that change what a subscription holds name what will be removed before they are sent.

### 4.3 Failures, Restore & Deletion

- `@failureNote(kind, raw, view)` says what failed, what was left unchanged and what to do next. The raw output sits under `@technicalDetails`. Offer **Try again** only for work that is safe to repeat.
- There is one restore dialog, `@restoreAction`. It names the source and the target, and it takes a safety backup first by default. Progress and results stay on the page through `@restoreRuns`.
- Deleting a subscription or a customer lists what goes with it, needs the name typed, and shows its progress. A record that is being deleted accepts no other change.

### 4.4 Dates, Sizes & Prices

The Go package `internal/control/display` and `static/format.js` hold the one format for each. A shared list of cases tests both, and `TestDatesAndSizesUseTheSharedFormats` refuses others.

| What | Format | Use |
| :--- | :--- | :--- |
| A moment | `24 Dec 2026, 03:28 UTC` | `formatTime`, `@exactTime`, `format.time` |
| A day | `24 Dec 2026` | `formatDateLabel`, `format.day` |
| How long ago | `5 minutes ago`, then `yesterday`, then the day | `@timeAgo`, `format.ago`. The exact time is the title. |
| A size | `46 MB`, `1.5 GB`. One KB is 1,024 bytes. | `formatBytes`, `formatPlanLimitMB`, `format.size`, `format.megabytes` |
| A price | `$19.00`, `GH₵1,250.50`, `XOF 9,000` | `planPrice`. The currency comes from **Tools & Settings > Currency**. |

Forms take a price as people write it (`19.50`). Storage keeps hundredths. Changing the currency does not convert saved prices.

### 4.5 One Website, One Home

- `domainToolGroups` in `domain_tools.go` is the one list of website tools. Every website and role gets the same bar in the same order. Phones open it as a full-screen menu.
- Home shows, in order: the setup steps that remain, what needs attention, server health for the administrator, allowances for others, running work and the newest websites.
- Global search finds pages, settings, websites, customers and subscriptions. The sidebar and top-bar buttons open the same one.

### 4.6 Tools & Settings

The administrator directory at `/tools-settings` groups destinations by task. Keep the label, description, search terms and destination together in `settings_directory.go`. Gate entries with the same capabilities as their pages. The `#find=` fragment restores the filter when navigating back. Subscription and website tools link to the appropriate chooser.

Each inner route renders only its own panel inside the shared subpage bar. Use `/tools-settings/components` for dependency checks, `/tools-settings/capacity` for the single allocation policy form and plan defaults, `/tools-settings/currency` for the currency of plan prices, and `/tools-settings/mail-server` for delivery configuration. The queue and delivery logs stay under `/tools-settings/mail`. Keep protected actions scoped to a named target and preserve authorization, confirmation and error feedback.

The named `settings` container stacks service rows and tables when the sidebar leaves 740px or less for content. Check keyboard focus, dismissals and touch controls in both themes, including the tablet width immediately above the mobile shell breakpoint.

## 5. Theme Persistence & FOUC Contract

- Every HTML document includes `<meta name="color-scheme" content="light dark">` followed immediately by `shell-init.js`.
- `localStorage['np-theme']` accepts `'system'` (or unset), `'light'`, or `'dark'`.
- When `'system'` (or unset), `shell-init.js` and `app.js` resolve against `window.matchMedia('(prefers-color-scheme: dark)')` and react to OS changes and cross-tab `storage` events.
- `localStorage['np-sidebar-collapsed']` (`'true'` / `'false'`) drives `document.documentElement.dataset.npSidebarCollapsed`.

---

## 6. Verification Checklist (Required Before Merging Any UI Change)

1. Run `make generate` (`templ` + Tailwind `v4.3.5` CSS build) so embedded assets are up to date.
2. Run `go test ./...`. It includes the guard checks in `design_system_test.go` and `page_scripts_test.go`.
3. Run all Node `.cjs` unit tests (`internal/control/web/*_test.cjs` and `internal/control/web/static/*.test.cjs`).
4. Visually verify Light + Dark modes and Desktop (`1440×900`) + Mobile (`390×844`) across Admin, Reseller, Client, and Support View—confirming identical sidebar/topbar geometry, zero horizontal overflow, and readable focus rings. Use the page by keyboard alone once.
