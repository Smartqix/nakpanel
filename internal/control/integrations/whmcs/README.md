# Nakpanel for WHMCS

1. Install the extracted nakpanel directory under modules/servers on the billing host. PHP needs cURL and JSON.
2. Create a dedicated API key with panelctl api-key create --name whmcs --cidrs BILLING_IP/32 --expires 2160h. Restrict it to the billing host. This key has provider-wide provisioning rights. Protect and rotate it.
3. Add a Nakpanel server in WHMCS. Use the certificate hostname, SSL, port 7443 and the key in Access Hash. Test Connection before assigning products.
4. Configure each product with an active plan slug, admin or reseller:ID, and a permanent unique installation ID shared by all products on this billing installation. Use lowercase letters, digits and hyphens. Never reuse service IDs.
5. Pilot with a test domain. Creation can be asynchronous. Check the panel task and retry the same service if the module reports an unconfirmed state. Never generate a second service for a retry.

Suspension and reactivation set the subscription lifecycle. Plan changes keep existing limits checks. Termination requests cancellation and leaves the data retained. This module never requests purge. Domain changes, passwords and customer sign-in use Nakpanel directly.

The WHMCS admin service tab shows the timestamp, disk and bandwidth for the exact service domain, provider and installation reference. Its read-only usage endpoint requires the original enrolling API key and a complete snapshot collected within 30 minutes. A replacement key will not inherit these readings. Missing measurements are displayed as unavailable. The module never changes invoices or estimates usage.
