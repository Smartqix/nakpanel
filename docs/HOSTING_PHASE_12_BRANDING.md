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
