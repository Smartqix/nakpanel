# Reseller branding

Administrators open **Resellers**, select an account, then use **Panel branding**.
Choose Nakpanel, Plum or Ocean, enter a display name of up to 48 characters and
select **Save branding**. Leave the name empty to use the standard name. Return
to Nakpanel and clear the name to reset both settings.

The next full page load shows the accent on actions, links and the sidebar. The
light or dark preference stays with the person using the panel. The accent
choices are predefined, with text labels and keyboard navigation. The form
accepts no CSS, external assets or arbitrary colors.

An active reseller with an active subscription sees the selected branding.
A customer sees it when their login has one active customer record owned by
that reseller. Ambiguous customer ownership, inactive providers and administrators
use the standard appearance. The sign-in screen stays independent of tenant
branding.

Only administrators can save branding. A stale form receives HTTP 409 if
another administrator changed the name or accent. Reload to review the current
settings before saving. The audit event `reseller.brand_updated` records the
reseller, selected accent and whether the account uses a custom display name.

## Activity email identities

An operator can provision an independent HTTPS panel hostname and permitted outbound sender for an active reseller. Verify DNS, TLS termination, the panel proxy, SMTP sender authorization and mail authentication first. Keep login and passkey enrollment on the configured origin. The custom hostname must deliver the Activity link safely to the correct panel. Never point it at tenant-controlled content.

Configure the panel service environment variable `NAKPANEL_RESELLER_IDENTITIES` with comma-separated, lower-case tuples of the reseller ID, hostname and address, for example `7|panel.studio.test|updates@studio.test`. Restart the panel service after changing the environment. In **Tools & Settings → Resellers**, select the reseller and enter that exact pair under **Panel branding → Activity email**. Clear both fields to restore server defaults. The unique hostname and address are reserved to one reseller at a time.

Delivery rechecks the approval and active ownership for each batch. The configured sender and Activity link apply to opted-in reseller and customer notifications only. Administrators, ambiguous ownership, inactive providers and revoked approvals use the server defaults. This does not configure DNS, issue a certificate or change the global SMTP transport.
