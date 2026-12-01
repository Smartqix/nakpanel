# Development policy

Nakpanel is in active development, before production release. Breaking changes
are allowed. Implement the current design directly.

- Do not preserve old APIs, schemas, configuration formats, or backup formats
  solely for backward compatibility.
- Do not add legacy adapters, compatibility shims, dual-read/write paths,
  backfills, or transitional migrations unless the user explicitly requests them.
- Development databases, fixtures, and test backups may be recreated for the
  current design instead of maintaining historical upgrade or restore paths.
- Remove obsolete code and update its callers, tests, and documentation together.
- Validate current supported behavior. Historical release and archive
  compatibility matrices are not required unless explicitly requested.
- Ubuntu 26.04 LTS (Resolute) is the only supported server OS. Ubuntu 24.04
  support, Noble-specific regression matrices and 24.04-to-26.04 migration are
  retired requirements. Reject unsupported server OS versions before mutation.
- Keep hosting PHP 8.3, 8.4 and 8.5, with their required extensions, isolated
  FPM/CLI execution and readiness checks. Internal tools use validated PHP 8.5.
  A native PHP 8.5-only profile does not satisfy the hosting runtime contract.
- Reuse the existing signed Resolute Surý provider and trusted PHP descriptors;
  do not substitute Noble packages or remove a required runtime to pass a gate.
- Keep current-version Ubuntu 26.04 backup/restore, application update and
  recovery, security and tenant-isolation requirements. Historical evidence
  stays attributed to its original OS/source; retired failures remain failures.
- The Ubuntu 26.04-only transition is phased. Report each phase before moving
  on, and follow the current authorization in the support plan. Code/default
  alignment and focused local verification do not establish hosted acceptance.
  Hosted tests require explicit authorization.

This policy supersedes backward-compatibility and backfill requirements in older
plans and verification documents. Historical reports describe past work; they
do not create continuing legacy-support obligations. A later explicit user
request can require a specific compatibility or migration path.

# Operator installation credentials

- For new development installations authorized by the repository owner, reuse
  the approved administrator bootstrap password from the operator workstation's
  `~/.config/nakpanel/admin-bootstrap-password`. The private installation record
  is `~/.config/nakpanel/INSTALLATION.md`.
- Transfer that credential through verified SSH to the target server's
  `/root/nakpanel-admin-password`, owned by root with mode `0600`. Supply the
  installation's administrator email and `--admin-password-file` explicitly.
  The nakpanel.com panel administrator is `admin@nakpanel.com`.
- Keep the credential in private operator configuration. Do not commit its value
  to source, documentation or fixtures, or add a universal installer password.
  If the private credential is unavailable, obtain it from the operator.
- Reset an existing account with the recovery CLI's `user set-password` command,
  which records the change and revokes existing sessions. Verify a new trusted
  HTTPS login afterward; preserve the account's role and two-factor settings.

# UI & UX Design System Policy

Every contributor and AI agent modifying UI templates, stylesheets, client
scripts, or HTTP error/auth HTML in `internal/control/web/` or
`internal/control/http/` MUST follow the unified Nakroteck-branded design system:

- **Read before editing**: Review `docs/UI_UX_DESIGN_SYSTEM.md` (and
  `docs/UI_UX_RESEARCH.md` for contrast/brand rationale) before changing any UI.
- **Single shell & Nakroteck tokens**: All authenticated routes (including
  `/account/2fa`) render inside `RoutedDashboardPage`; never reintroduce
  `/?legacy=1`, `DashboardPage`, alternative shells, or competing page-header or
  Mail patterns. Use only the Nakroteck `--np-*` tokens (`#a6389e`, `#6503a6`,
  `#1a1a2e`, `#261b31`, `#110c1a`, `#1a1326`)—no hardcoded hex colors outside
  `:root` / `:root[data-np-theme="dark"]` and never reintroduce retired
  cobalt/amber colors.
- **Tailwind CSS v4.3.5 & cascade isolation**: Wrap feature CSS files in
  `@layer features { ... }` and never style `.np-routed-*`, `.np-side*`,
  `.np-sidebar-toggle`, `.np-theme-toggle`, `.np-icon`, `.np-icon-button`, or
  bare `body` inside feature stylesheets. Use `@icon(...)` from `icons.svg`
  (`stroke="currentColor"`) for all UI icons.
- **Verify after UI edits**: Run `make generate` (`templ` + Tailwind v4.3.5
  CSS build), `go test ./...` (including `design_system_test.go`), and the
  `.cjs` UI unit tests, and check Light + Dark and Desktop + Mobile viewports.
