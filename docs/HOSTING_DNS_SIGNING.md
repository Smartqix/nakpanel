# DNS signing and wildcard certificates

Both features are opt-in. A plan grant never creates a signing key or changes a registrar. For an existing subscription, review its effective permissions after applying a plan. Check its overrides and any reseller limits. A server administrator can compare plans under Tools & Settings → Hosting controls.

## DNSSEC

1. Enable DNS for the plan. Allow DNSSEC in DNS defaults. Confirm the site has its own primary zone. Validate responses, transfer restrictions and serial propagation to each secondary before proceeding.
2. As a recently authenticated administrator open the domain's DNS settings. Under Authoritative mode choose primary, enable signing and save. Wait for the DNS job. The checkbox indicates requested configuration. Check the actual signatures separately.
3. On Ubuntu 26.04 use `rndc dnssec -status example.org`, inspect `dig +dnssec @ns1.example.org example.org DNSKEY` and repeat at every authoritative server. Confirm current signatures and matching keys. Inspect the active public signing key below `/var/lib/bind/nakpanel/zone-<id>/`. Derive the DS with `dnssec-dsfromkey -2 <public-key-file>.key`. Never distribute the private key.
4. Publish the matching DS through the parent operator only after verification. Check validation through independent recursive servers. Monitor key changes, expiry and parent updates. Panel DNSKEY and DS observations alone do not establish validation.
5. To stop signing remove the DS from the parent first. Wait for the previous TTL and confirm the DS has expired independently. Explicitly acknowledge removal in the mode form. Deleting a subscription or downgrading its plan is not a DNSSEC retirement procedure. Existing signing is retained when the plan permission is revoked. Protect key material in encrypted server backups and rehearse recovery before publishing DS.

## Wildcard ACME

The existing ACME action and automatic renewal can request the apex and one wildcard. The plan must allow TLS and wildcard TLS, the primary zone must be active and no other subscription may host descendant sites. The operator must also confirm control over all delegated names and aliases. Do not enroll shared namespaces.

* Provision a separate delegated dynamic zone for `_acme-challenge.example.org.` on the local BIND primary. Configure its own authoritative nameservers, restricted transfers and a dedicated TSIG key authorized only to update TXT at that exact owner. Do not enable unrestricted dynamic updates on the website zone. Ensure both public resolvers can see the delegated answer. Keep positive and negative caching short enough for validation. Monitor and back up the independent zone and its server-side policy separately.
* Put only that site's NSUpdate key at `/etc/nakpanel/dns01/<site-id>-<domain>.key` on the agent. Use root ownership, mode 0700 on the directory and 0600 on the regular file. The agent uses `/usr/bin/nsupdate` over TCP to loopback, checks the challenge through Cloudflare and Google, and removes only the exact proof on completion or error. Investigate cleanup failures and stale TXT values.
* Issue from SSL/TLS. Verify the served SANs and expiration date. This does not add wildcard vhosts or create hosted subdomains. Recheck DNS and tenant ownership before each delegation change. An enrolled but ineligible site fails issuance. Retire enrollment by securely moving the key out of the enrollment directory, issuing a replacement with HTTP verification and checking coverage before revoking the old certificate.

Keep public issuance disabled on disposable qualification domains. Use local fixtures for challenge updates and ACME authorization. Independent public DNS, CA issuance and registrar operations require separate evidence.

When enabling signing again, the agent removes inactive BIND signing cache files before the zone reload. It keeps the original keys and key state. BIND can advance the signed serial separately while creating signatures. Compare the stored serial to the input serial in `rndc zonestatus`, then verify that each secondary serves the current signed serial and expected records. The Multipass DNS check performs that comparison on the primary.
