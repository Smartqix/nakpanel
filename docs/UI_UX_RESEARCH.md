# Nakpanel UI/UX Research & Audit

This document records the live brand extraction from `https://www.nakroteck.net`, WCAG 2.2 AA contrast verification, the pre-unification Nakpanel UI divergence audit, and the Modern Web Guidance engineering standards adopted for Nakpanel.

All implementation rules derived from this research are codified in [UI_UX_DESIGN_SYSTEM.md](UI_UX_DESIGN_SYSTEM.md).

---

## 1. Live Brand Extraction (`https://www.nakroteck.net`)

Inspected across `/`, `/hosting`, `/vps`, and `/domains` (`public-YIayslvD.css`, Google Fonts `Inter`, `bootstrap-icons@1.11.3`).

### 1.1 Core Brand & Semantic Tokens (`:root`, `.nk-public`, `--lc-*`)

| Role on `nakroteck.net` | Source Token | Exact Value | Observed Usage |
| :--- | :--- | :--- | :--- |
| **Brand Primary (Magenta-Orchid)** | `--color-primary` | `#a6389e` | Primary CTAs, active nav links, focus rings, badges, brand cube |
| **Brand Primary Dark (Deep Violet)** | `--color-primary-dark` | `#6503a6` | Button hover, dark brand gradients, accent ink on soft lilac |
| **Brand Primary Light (Orchid)** | `--color-primary-light` | `#c060b8` | Highlights, dark-mode primary, chat launcher gradient (`#c05ab8` → `#6503a6`) |
| **Brand Secondary (Ocean Blue)** | `--color-secondary` | `#066aab` | Informational links & technical secondary accents |
| **Success / Accent (Emerald)** | `--color-accent`, `--color-success` | `#22c15e` (`#15803d` ink / `#e9f9ef` bg) | Checkmarks, savings/status badges, active indicators |
| **Warning (Amber)** | `--color-warning` | `#f59e0b` (`#8a4b08`–`#92400e` ink / `#fff5df` bg) | Pending/warning badges & callouts |
| **Danger (Crimson)** | `--color-danger` | `#d63637` (`#dc2626`, `#b91c1c` ink / `#fef2f2` bg) | Destructive & error notices |
| **Deep Space Navy-Plum** | `--color-dark` | `#1a1a2e` (stepped `#252542` / `#3a3a5c`) | Top utility bar, footer, primary dark chrome |
| **Midnight & Rich Plum** | `.nk-launch`, `.hero-dark` | `#21132f`, `#241631`, `#35143d` | Hero & modal backdrops with radial glows `#4e2b63`, `#763c86` |
| **Primary Ink** | `--nk-ink` | `#261b31` | Deep plum-charcoal headings & body copy |
| **Muted Ink** | `--nk-muted` | `#665d6d` | Secondary descriptions, metadata, muted labels |
| **Hairline Border** | `--nk-line` | `#e4dfe8` | Card & section dividers, soft lavender-gray hairlines |
| **Surfaces & Lilac Tints** | `--lc-soft`, `--lc-tint` | `#ffffff`, `#f8f6fa`, `#f8f3fb`, `#f1e9f6` | Light-first cards, tinted strips, soft lilac bands |
| **Secondary Page Consistency** | `/hosting`, `/vps`, `/domains` | Consistent palette | `/hosting` (`#241631` hero, `#f1e9f6` support), `/vps` (`#1a1a2e` → `#3b1f6e` hero, `#a6389e` CTA), `/domains` (`#f9e3d3` warm peach hero, `#1a1a2e` pill, `#a6389e` CTA, `#15803d` green pricing) |

### 1.2 Brand Mark, Typography & Geometry

- **Brand Mark**: Isometric 3D magenta-violet (`#a6389e` → `#6503a6`) hexagon/cube containing a crisp white lowercase `n`, paired with lowercase `nakroteck` wordmark (monochrome white `#ffffff` on `#1a1a2e` dark footer). Nakpanel adapts this into a compact magenta-violet gradient badge (`linear-gradient(135deg, #c060b8, #a6389e 50%, #6503a6)`) with a crisp white `n`.
- **Typography**: `"Inter", -apple-system, BlinkMacSystemFont, sans-serif` (weights 400–800) + system monospace (`ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, ...`). Nakpanel already bundles `Inter` locally at `/assets/fonts/inter-variable.woff2` with zero external CDN dependencies.
- **Geometry & Depth**: Clean light-first surfaces (`#ffffff` / `#f8f6fa`) with `1px solid #e4dfe8` borders, restrained shadows (`0 1px 2px` on resting cards, deeper plum-tinted shadows on floating popovers/modals), and generous rounding (`6px` / `8px` / `12px` / `16px` / `9999px` pills).

---

## 2. WCAG 2.2 AA Contrast Verification Matrix

Every semantic color pair in Nakpanel is verified against WCAG 2.2 AA requirements ($\ge 4.5{:}1$ for normal text, $\ge 3.0{:}1$ for large text, icons, and UI control boundaries).

### 2.1 Light Mode (`:root`, `color-scheme: light`)

| Foreground / Background Pair | Foreground | Background | Ratio | Standard |
| :--- | :--- | :--- | :--- | :--- |
| Primary ink on surface | `#261b31` | `#ffffff` | `16.36:1` | AAA |
| Primary ink on canvas | `#261b31` | `#f8f6fa` | `15.23:1` | AAA |
| Muted ink on surface | `#665d6d` | `#ffffff` | `6.27:1` | AA |
| Muted ink on canvas | `#665d6d` | `#f8f6fa` | `5.83:1` | AA |
| Faint ink on canvas | `#6e6477` | `#f8f6fa` | `5.21:1` | AA |
| Primary brand on surface | `#a6389e` | `#ffffff` | `5.71:1` | AA |
| Primary link ink on surface | `#8f2d88` | `#ffffff` | `7.24:1` | AAA |
| Primary dark on soft tint | `#6503a6` | `#f8f3fb` | `9.07:1` | AAA |
| White text on primary button | `#ffffff` | `#a6389e` | `5.71:1` | AA |
| White text on hover button | `#ffffff` | `#6503a6` | `9.92:1` | AAA |
| Sidebar text on rail | `#e8e1ef` | `#1a1a2e` | `13.36:1` | AAA |
| Sidebar muted on rail | `#b4a9c4` | `#1a1a2e` | `7.65:1` | AAA |
| Sidebar active text on fill | `#ffffff` | `#2b1d3d` | `15.60:1` | AAA |
| Sidebar active bar on rail | `#d47dd0` | `#1a1a2e` | `6.21:1` | AA |
| Input / control border on surface | `#92879d` | `#ffffff` | `3.40:1` | UI 1.4.11 |
| Success pill text on bg | `#15803d` | `#e9f9ef` | `4.60:1` | AA |
| Warning pill text on bg | `#8a4b08` | `#fff5df` | `6.27:1` | AA |
| Danger pill text on bg | `#b42318` | `#fef2f2` | `6.01:1` | AA |
| Info pill text on bg | `#066aab` | `#eff6ff` | `5.28:1` | AA |

### 2.2 Dark Mode (`:root[data-np-theme="dark"]`, `color-scheme: dark`)

| Foreground / Background Pair | Foreground | Background | Ratio | Standard |
| :--- | :--- | :--- | :--- | :--- |
| Primary ink on canvas | `#f2edf7` | `#110c1a` | `16.71:1` | AAA |
| Primary ink on surface | `#f2edf7` | `#1a1326` | `15.65:1` | AAA |
| Muted ink on surface | `#b8aec6` | `#1a1326` | `8.50:1` | AAA |
| Faint ink on surface | `#9f93af` | `#1a1326` | `6.24:1` | AA |
| Primary link ink on surface | `#d47dd0` | `#1a1326` | `6.56:1` | AA |
| White text on primary button | `#ffffff` | `#a6389e` | `5.71:1` | AA |
| White text on hover button | `#ffffff` | `#8f2d88` | `7.24:1` | AAA |
| Sidebar text on dark rail | `#ede7f4` | `#140e20` | `15.57:1` | AAA |
| Sidebar muted on dark rail | `#a99db9` | `#140e20` | `7.37:1` | AAA |
| Sidebar active text on fill | `#ffffff` | `#35143d` | `15.92:1` | AAA |
| Sidebar active bar on dark rail | `#c060b8` | `#140e20` | `5.04:1` | AA |
| Input / control border on surface | `#7f7299` | `#1a1326` | `4.09:1` | UI 1.4.11 |
| Success ink on surface | `#5ee58e` | `#1a1326` | `11.22:1` | AAA |
| Warning ink on surface | `#fcd34d` | `#1a1326` | `12.50:1` | AAA |
| Danger ink on surface | `#fca5a5` | `#1a1326` | `9.50:1` | AAA |
| Info ink on surface | `#7cc4fa` | `#1a1326` | `9.56:1` | AAA |

---

## 3. Pre-Unification Nakpanel Divergence Audit

Before unification, users saw different shells, sidebars, topbars, and styling across routes for five concrete technical reasons:

1. **Coexisting Legacy Shell (`/?legacy=1`)**: `pages.templ` (`DashboardPage` + `sidebarNav` + `dashboardSections`) still served an older client-side SPA with `.np-side`, disabled placeholder nav items, and no theme toggle, command palette, or collapse toggle, alongside `workspace.templ` (`RoutedDashboardPage` + `routedSidebar`).
2. **Route-Scoped `.np-domains` Body Class + CSS Cascade Leak**: `domainWorkspaceClass()` applied `.np-domains` only on `/sites*` routes, and unlayered `domains.css` loaded after `app.css` overrode global shell geometry (`.np-routed-top` `52px → 64px`, `.np-routed-content` padding, `.np-icon` `18px → 20px`, `.np-icon-button` `30/32px → 44px`, and hiding `.np-top-secondary` on mobile—which `operations.css` then counter-overrode).
3. **Conflicting Token & Scale Rules inside `input.css`**: `.np-routed` re-declared `--np-ink: #1f2733` / `#e5ecf6`, unlayered `14px` rules fought `@layer components` `13px` rules, and legacy cobalt/amber hexes (`#2563eb`, `#4f8cff`, `#172033`, `#e09a27`, `#d99322`) remained embedded across rules and Ace Editor themes.
4. **Role/Scope Ambiguity & Standalone Auth Pages**: `routedSidebar` switched between Admin, Reseller, and Client (or Support View) menus without a clear inline scope indicator, and `/account/2fa` rendered outside `RoutedDashboardPage` without the sidebar or topbar.
5. **Multiple Header, Mail, and Icon Grammars**: Pages used four different header classes (`.np-routed-page-head`, `.np-page-head`, `.np-domain-object-header`, `.np-op-heading`); Admin `/mail` redirected to `mail_design.templ` while Client/Support `/mail` rendered the older `mail_workspace.templ`; and four `domain-icons/*.svg` assets used `<img>` with hardcoded `stroke="#526174"` that broke dark mode.

---

## 4. Modern Web Guidance Engineering Decisions

- **Tailwind CSS `v4.3.5` Native Cascade Layers**: Uses `@layer theme, base, components, features, utilities;` with `@import "tailwindcss";`, `@source`, and `@theme` so feature stylesheets live in `@layer features` and cannot accidentally override shell/base rules.
- **Color Scheme & FOUC Prevention**: `<meta name="color-scheme" content="light dark">` in every document `<head>`, `:root { color-scheme: light dark; }` paired with `[data-np-theme="light"|"dark"]`, synchronous `shell-init.js` before first paint, OS `prefers-color-scheme` fallback + `change` listener, and cross-tab `storage` sync.
- **Native `<dialog>` Modality & Scroll Containment**: `overscroll-behavior: contain` on `dialog:modal` and `overflow: hidden; overscroll-behavior: contain;` on `dialog::backdrop`, with `autofocus` on safe Cancel actions in destructive confirmations.
- **Container-Query Responsive Tables**: Preserves semantic `<table>` / `<thead>` / `<th scope="col">` and `data-label` mobile card stacking with zero horizontal page overflow.
- **Accessible Navigation & Indicators**: Single-row scrollable tabs with bottom border indicators (never color-alone), status pills pairing dot/icon + text, skip-to-main link (`#main-content`), `>= 44×44px` mobile touch targets, `prefers-reduced-motion: reduce`, and `@media (forced-colors: active)` fallbacks.
