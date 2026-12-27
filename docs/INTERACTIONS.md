# Panel Interactions

The embedded `interaction.js` loads before the main UI and Git scripts.
Existing AJAX workflows use `NakpanelUI.fetch` for same-origin requests,
JSON negotiation, mutation CSRF headers, a bounded timeout, and consistent
session/error messages. Non-JSON partial refreshes explicitly request HTML.
Mutation requests are never automatically replayed after network uncertainty.

Links and forms load the next page without a full reload. The router in
`navigation.js` swaps the page content, loads any scripts the next page needs
and moves the focus. A full load follows a panel update, a download or a change
of account.

A form sent by the router carries `X-Nakpanel-Fragment: main`. Success is a
redirect (303). A refusal is JSON, `{"error": "…", "field": "…"}`, with a status
of 400 or above. The message appears beside the field, the first wrong field
gets the focus and the typed values stay. Without the header, a refusal is a
redirect back with the message.

Busy-state helpers restore each submit control's previous disabled state.
Database and Git pages keep their scoped polling, and server tools keep
operation polling.

For new enhanced forms, use the shared request helper and the contract above.
Preserve non-secret values on failure, prevent duplicate submissions, and
distinguish accepted work from completed work. Refresh only the affected
resource view, without replacing a dirty form. Keep CSRF, authorization, and
idempotency checks server-side. Do not automatically retry mutations or persist
secrets in browser storage.

See section 4.2 of the [design system](UI_UX_DESIGN_SYSTEM.md) for the helpers.

Tests: `node --test internal/control/web/*test.cjs internal/control/web/static/*.test.cjs` and `go test ./...`.
