# Mail hosting (Stalwart)

Nakpanel hosts tenant mailboxes on one multi-tenant [Stalwart](https://stalw.art)
instance per node (pinned to v0.11.8). The panel treats Stalwart exactly like
nginx and BIND: intent lives in PostgreSQL, the agent renders
`/etc/stalwart/config.toml` deterministically from that intent
(`configure_mail` op), writes it atomically, and restarts the service.

## How provisioning works

- **Domains** — enabling mail on a domain (`panelctl mail enable <domain>` or
  the subscription's Mail tab) links the `mail_domains` row to the hosted
  site. An explicit `--subscription` must own that site. Either interface
  can then change the same mail settings without moving mailboxes. The
  `configure_mail` job then generates an RSA-2048 DKIM keypair (selector
  `nak1`, private key root-only under `/var/lib/nakpanel/dkim/<domain>/`),
  renders the Stalwart config, and reconciles `MX`, `SPF`, `DKIM`, and `DMARC`
  records in the selected primary BIND zone. External DNS receives publication
  requirements instead. Re-running is
  idempotent: the key is never regenerated and unchanged intent skips the
  service restart. (Stalwart normalizes and rewrites `config.toml` at boot,
  so the agent tracks the last rendered intent in
  `config.toml.nakpanel-intent` and compares against that.)
- **Mailboxes and aliases** — Stalwart's directory is the panel database
  itself. The agent config points Stalwart's SQL directory at the read-only
  `stalwart_accounts` / `stalwart_emails` / `stalwart_domains` views, so
  creating a mailbox is a single scoped `INSERT`; no Stalwart API calls, no
  reload. Passwords are stored as argon2id hashes which Stalwart verifies
  natively. Deleting the row removes the account from the directory
  immediately (directory cache TTL is 30 s).
- **Webmail** — Roundcube uses the operator's shared HTTPS address. Its local
  IMAPS connection on 993 and SMTP STARTTLS connection on 587 verify the
  configured mail hostname. Users sign in with their full mailbox address.
  Follow the [service TLS procedure](SERVICE_TLS.md#domain-webmail-setup).
- **Routing** — inbound recipient domains are looked up live from
  `stalwart_domains` (an expression in `queue.outbound.next-hop`), so a
  disabled or deleted domain stops receiving mail as soon as the row changes.

## Subdomain DNS and readiness

Enable mail from an existing active subdomain's Mail tab. Parent and child
mail identities are separate; `hello@shop.example.test` and
`hello@example.test` do not share a mailbox automatically.

For `shop.example.test` using the `example.test` parent zone, the managed
records are scoped to the child:

| Host in parent zone | Type | Value |
| --- | --- | --- |
| `shop` | MX | `10 mail.shop.example.test` |
| `mail.shop` | A | The mail server's public IPv4 address |
| `shop` | TXT | `v=spf1 mx ~all` |
| `nak1._domainkey.shop` | TXT | The generated public DKIM record for this child |
| `_dmarc.shop` | TXT | `v=DMARC1; p=<selected policy>; rua=mailto:postmaster@shop.example.test` |

Custom/external MX, SPF and authentication records are preserved. Conflicting
custom routing receives a DNS action notice instead of another SPF or mixed
local/external MX records. CNAME conflicts and active service-hostname
collisions stop mail DNS changes and report the reason. A label such as `mail`
is allowed when it does not collide with an active endpoint.

An NS delegation at `shop` means the delegated provider controls that child;
Nakpanel does not publish ineffective mail records below that cut in the
parent zone. A separate local child zone uses apex hosts (`@`, `mail`,
`nak1._domainkey`, `_dmarc`) and needs matching parent/child NS sets. Nakpanel
reports a missing or different delegation and preserves the parent's records.
With external DNS, publish the requirements shown in the Mail page, including
the actual public DKIM key returned by the agent. The private key stays on the
server. Do not combine the local SPF example with a separate existing SPF
policy; explicitly choose or edit the routing policy first.

The Mail page distinguishes mail setup pending/failed, DNS pending/failed,
DNS action required and DNS applied locally. The latter requires the current
zone revision to be acknowledged; it does not verify public delegation,
propagation or external delivery. DNS record edits, mode changes and applied
template changes queue a mail readiness recheck. After resolving a reported conflict, that existing worker
refreshes the notice. Mail setup failure, malformed acknowledgements and missing
requested DKIM output remain failures. A child DNS failure is reported without
blocking the reconciliation of independent mail domains.

## Plan limits

`plans.max_mailboxes` flows into the subscription's hosting policy and is
enforced in front of provisioning: the (limit+1)th mailbox returns
`quota exceeded`, the same fail-closed gate sites and databases use. The
per-mailbox storage quota comes from the plan policy (`mail.mailbox_quota_mb`)
and is enforced by Stalwart's account quota.

## Mail lifecycle and subdomain limits

Parent and child mailboxes/aliases consume the subscription's shared allowances.
Two creates competing for the last slot use the existing subscription mutation
lock; only one succeeds. A finite mailbox storage cap also applies to requests
for a larger or unlimited mailbox. An edit must name an existing account in the
selected mail domain; a supplied unused ID cannot insert an account or bypass
the create limit.

Customer/subscription suspension revokes directory entries in the lifecycle
transaction. Revoking mail through subscription policy or a synchronized plan,
or disabling a mail domain, also revokes directory access immediately. Plan and
custom entitlement writes resolve subscription overrides before revoking access.
Mail acknowledgements check the current account revision as well as the mail
settings, preventing an older decision from overriding revocation or reactivation.
Reactivation still needs current convergence and restores only enabled, entitled
mail domains. The Mail page shows unavailable service instead of local DNS
readiness until mail is effectively enabled and its configuration is acknowledged.

Website-only suspension keeps existing mail. Its existing mail-domain settings
remain editable while web hosting is off, provided its subscription is active
and the site is not being removed. Mail disable and suspension retain mailbox
IDs, password hashes, aliases, message storage and signing keys; they are not
permanent deletion requests.

Permanent child removal uses the existing dependency preview, current digest,
hostname confirmation and permanent-removal acknowledgement. The preview lists
the child's mail domain, mailbox and alias dependencies without mailbox secrets.
The reservation is scoped to the selected child and records the owning customer,
subscription and actor. A permanent deletion has a different scope from disable;
review its listed dependencies before confirming it.

## Deliverability

- **Outbound rate limiting** — every domain is capped by
  `mail_settings.outbound_rate_limit` (default `200/1h`, rendered as a
  Stalwart outbound queue limiter keyed on the sender domain). Excess mail is
  deferred, not silently dropped. Note that the limiter counts every queued
  delivery for the sender domain, including local ones — size the limit
  accordingly for tenants with heavy internal mail.
- **Spike alerts** — a 15-minute sweep asks the agent for Stalwart's queue
  backlog per sender domain (loopback management API) and raises a deduped
  `mail_outbound_spike` warning notification once a domain's backlog reaches
  `mail_settings.queue_alert_threshold` (default 50). A compromised WordPress
  install shows up here instead of in a blocklist.
- **Smarthost** — `panelctl mail relay set --host smtp.provider.example
  --port 587 --username u --password p` routes all external outbound mail
  through a transactional relay instead of the shared host IP;
  `panelctl mail relay clear` restores direct delivery.

## Operator steps the panel cannot do for you

- **PTR / reverse DNS (required)** — set the reverse DNS of the node's public
  IP to the mail hostname (`panelctl mail settings` shows it; set it with
  `panelctl mail settings --hostname mail.example.com`) at your VPS or IP
  provider. Without a matching PTR record most large providers will junk or
  reject your mail regardless of SPF/DKIM/DMARC.
- Make sure your provider does not block outbound port 25, or configure a
  smarthost.

## Explicit follow-ups (not in v1)

- IP warmup, reputation monitoring, and feedback loops (operational
  discipline, not code).
- Catch-all addresses, arbitrary Sieve programs and general JMAP client access.
  Aliases still resolve only to mailboxes of the same subscription. Forwarding
  a copy from a mailbox is managed separately under Replies and forwarding.
- Fully automatic issuance of service certificates. Configure trusted mail
  and webmail certificates and renewal as described in [Service TLS](SERVICE_TLS.md).
- Per-relay certificate pinning. The renderer sets
  `tls.allow-invalid-certs = false` for the smarthost. Verify the actual
  connection, TLS policy and delivery before sending customer mail.
- Running Stalwart as a dedicated system user with `CAP_NET_BIND_SERVICE`
  instead of root.

## Phase 10.2 mailbox rules

Open **Websites → Mail → More actions → Replies and forwarding** beside an
enabled mailbox. The subscription must permit mail. The active owner,
reseller or provider must also know the current mailbox password. Support
view has no rule editor. The password is verified against the mailbox hash
and used for this one request against the loopback Stalwart JMAP service.
It is never saved with the rules or included in the audit event.

- Enable **Autoresponders** on the hosting plan and synchronize it to permit
  new automatic replies. Enter plain text with an optional last day in UTC.
  The setting controls permission to configure replies. Removing permission
  does not revoke a running script. Saving without a reply removes it.
- Choose one forwarding destination and confirm it explicitly. The mailbox
  keeps the original. Check the recipient, privacy implications and delivery
  before using this with customer data. The destination may be external.
  Mail forwarding depends on the sending host and recipient policies.
- Choose one exact From address for filing in Junk. Matching messages bypass
  reply and forwarding. The rule does not classify other mail as spam.
- List, bulk, auto-submitted, bounce and X-Spam-Flag YES messages bypass
  automation. Forwarding also requires a Message-ID, suppresses duplicate
  IDs for 24 hours and skips senders matching the destination.

The generated script runs on Stalwart 0.11.8. The client requires the root-owned
listener on 127.0.0.1:8446 and refuses redirects, unexpected accounts,
conflicting active filters and stale edits. The panel records pending intent
before applying changes. After a timeout, open the editor to review and
resubmit or clear the rules. Keep the mailbox enabled until removal is
verified. Clear rules before renaming or deleting an address or deleting its
domain, website or subscription. If service was suspended, re-enable it to
clear rules. Message storage and mailbox credentials are managed
separately.

Run the opt-in Stalwart integration **only on a fresh, disposable .test mailbox**
inside a qualification guest. Pass its address as NAKPANEL_RULES_TEST_MAILBOX
and a private password-file path as NAKPANEL_RULES_TEST_PASSWORD_FILE to
TestStalwartMailRules in internal/control/mailrules. The test installs, edits,
deactivates and deletes its own script. An external delivery test still
requires a controlled recipient, independent DNS and sender authentication.

## Phase 15 delivery diagnostics and customer sending limits

**Websites → Mail → Check mail delivery** compares the domain's records at
Cloudflare and Google DNS with the expected MX, mail service address, SPF,
public DKIM key and DMARC policy. External DNS owners can expand the generated
public key. A custom policy may be intentional. Review any differences before
replacing records. The same check verifies the local IMAPS, SMTP TLS and SMTP
STARTTLS endpoints. It runs on request and sends no messages.

**Tools & Settings → Mail server settings → Check reverse DNS** compares the
configured mail hostname with PTR answers for its public addresses. Verify
that the provider uses the same source IP for outbound mail. A relay may use
a different IP. The panel cannot establish inbound firewall reachability,
outbound port 25 access or inbox placement from these checks.

Set **External recipients per hour** under **Service plans → Resources** and
synchronize subscriptions. Zero selects the default of 200. The lowest active
mail subscription allowance applies to all of a customer's domains. An
authenticated external SMTP recipient reservation consumes one slot even if
the client later abandons the transaction. PostgreSQL serializes reservations
by customer and resets usage at the next UTC hour. Stalwart refuses further
external recipients until capacity is available. The existing sender-domain
queue throttle still applies independently.

The customer can see current usage in **Websites → Mail**. Administrators
can review counts and refusals under **Mail server settings → Customer
sending limits**. Pause a customer while investigating suspicious submissions
and check the queue and delivery logs. Change compromised credentials, review
forwarding rules and inspect websites before resuming. Each pause or resume
writes an audit event. Resuming preserves usage. The control covers SMTP
submissions through this Stalwart instance. Local recipients, existing queued
mail, automatic forwarding and applications using another provider are outside
this budget.

### Authorized disposable VM verification

1. Take a recovery backup. Apply migration 20270101000118 with the other
   current migrations, then install the matching agent and panel. New installs
   grant the directory role access in phase18-install.sh. Existing roles get
   the function grant during migration. Check that the directory role can
   execute nakpanel_reserve_mail_recipient(text) and cannot edit mail_sending.
2. Choose **Rebuild mail configuration** in **Mail server settings**. Expect
   a service restart when the configuration changes. Check Stalwart's startup
   log for configuration or SQL errors and verify existing IMAP access.
3. Create two test domains for one customer and another for a second customer.
   Set a limit of two for the first. Verify delivery diagnostics with the
   controlled DNS zones and confirm the DKIM key matches the published key.
   With a trusted SMTP connection and a test mailbox on each domain, reserve
   one external RCPT per domain using a controlled address. Use RSET before
   DATA to avoid delivery. Expect the third external recipient to be refused.
   Check the second customer remains independent, local delivery still works
   and an unauthenticated connection cannot relay.
4. Pause, resume and inspect the audit events, then verify the hourly reset.
   In a separately authorized external delivery test, confirm the sending IP,
   SPF, DKIM and DMARC results, inbound reply and webmail login. Keep existing
   customer MX records in place pending acceptance.
5. On failure, stop submissions and restore the matching database, binaries
   and root-only Stalwart configuration from the recovery point. Confirm
   directory access and existing messages before reopening mail.

The integration uses the pinned Stalwart
[recipient relay decision](https://github.com/stalwartlabs/mail-server/blob/v0.11.8/crates/smtp/src/inbound/rcpt.rs)
and [SQL expression support](https://github.com/stalwartlabs/mail-server/blob/v0.11.8/crates/common/src/expr/functions/asynch.rs).

### Spam rules on Stalwart 0.11.8

Nakpanel sets `spam-filter.resource` to the upstream [2.0.5 TOML release](https://github.com/stalwartlabs/spam-filter/releases/tag/v2.0.5).
The upstream latest release no longer provides that file format. Stalwart
imports the rules on first successful startup and keeps their version and
lookup tables in its settings database. Regenerating the mail configuration
does not replace those tables. Check the service journal after setup for
`config.build-error` or a failed spam filter fetch. Verify the server can
reach the release asset over HTTPS before retrying mail configuration.
Requalify the rules with the mail server on version changes.
