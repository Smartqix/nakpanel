# Single-server hosting

## Setup

1. Configure stable addresses with your VPS provider and in Ubuntu 26.04. Check inbound reachability and routing, including IPv6, before publishing them. In **Tools & Settings → IP addresses**, register the server IPv4 as shared and make it the default. A shared IPv6 default is optional. An address on a private network is useful for a lab. It will not provide Internet reachability.
2. In **DNS settings → SOA & Nameservers**, set the provider's nameserver pair. Set delegation and required glue at the registrar. In-zone nameserver addresses are generated from the service IP. Two names on one VPS share the same failure risk. For resilience, use a secondary on another network. Review **Apply & History** separately before changing existing zones.
3. Enable DNS and select hosted DNS under **Service Plans → Defaults**. The address pool stays inactive until a shared IPv4 default is selected. Active hosted sites get the current template after provisioning. External DNS, disabled templates, existing zones and subdomains sharing an existing parent zone keep their own setup paths. With no default, use the domain DNS page to initialize a zone manually.
4. For dedicated website routing, enable dedicated addresses in the plan and sync the subscription. Register an unused address per family against the subscription. New zones select these ahead of shared defaults. Under **Website routing**, select a domain to change existing A and AAAA records. Review overrides first. A plan downgrade prevents new dedicated assignments. Move already assigned zones before releasing a reservation. A dedicated address is an exclusive allocation for managed website DNS. Nginx still uses name-based virtual hosts on the server listeners. The pool does not change network interfaces, restrict incoming Host headers, or change outbound SMTP source IP.
5. Start from **Service Plans → WordPress Starter** for a new WordPress subscription. Review quotas and activate the draft. Check the domain overview, Toolkit health, HTTPS, and backup and restore after installation.
6. For mail-only domains, provisioning follows the plan’s mail, DKIM and DMARC settings. Create a mailbox, verify public records, check reverse DNS, and test delivery and a reply from outside the server. For external DNS publish the records with your provider. See [mail operations](MAIL.md) and [service certificates](SERVICE_TLS.md).

## Acceptance on an isolated Ubuntu VM

Run the current migrations, create a disposable service plan and customer and record the initial DNS, service and storage states. Use the installed version of Stalwart for the SMTP test.

- Check admin access to the pool, rejection of unbound addresses, a shared default and a dedicated reservation. Reject reuse by another subscription. Check IPv4 and IPv6 responses from the authoritative server, website content, nameserver glue, stale revisions, preserved custom records and refusal to remove an address still in use.
- Provision a root, subdomain, mail-only and DNS-only domain. Compare A, AAAA, NS, SOA, MX, SPF, DKIM and DMARC answers with the applicable services. Verify external DNS stays external.
- Check mail submission with two mailboxes sharing a customer allowance, a pause and resume, plus local delivery. Follow the service TLS drills for a controlled public or staging ACME endpoint.
- Check WordPress and application setup, service plan editing, domain readiness, mail queue and settings in light and dark themes at phone and desktop widths. Verify a backup and restore using disposable content. Retain existing production plans and recovery points.

The integrated address lifecycle test uses a disposable PostgreSQL schema with NAKPANEL_REMOVAL_TEST_DSN. The VM run and public Internet verification are separate checks.
