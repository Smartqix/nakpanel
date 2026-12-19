# Authoritative DNS cutover check

Use this operator-side Go command to compare a reviewed zone with each authoritative address you intend to use. It runs separately from the Nakpanel service. It performs no delegation, DNS update, zone transfer or service changes.

## Prepare the check

Build from the repository root with the project's Go toolchain. The tests use in-memory DNS packets and do not open network sockets.

```sh
go test ./tools/dns
go build -o /tmp/nakpanel-dns ./tools/dns
/tmp/nakpanel-dns --help
```

Copy [the offline sample](testdata/expected.json) to a private file. Replace the example domain, serial and every value with the reviewed settings from your migration plan. Use one JSON file per zone. The expected data must be independent of the public answers being tested.

| Field | Expected input |
| --- | --- |
| zone | Fully qualified ASCII domain. Use the ASCII form of internationalized names. |
| serial | Exact unsigned 32-bit SOA serial for the target change. |
| records | Up to 24 named sets, each with a relative name, type and up to 32 values. |
| name | Use `@` for the zone apex or a relative name such as `www`, `mail`, `_dmarc` or `selector._domainkey`. Wildcards are rejected. |
| type | A, AAAA, CNAME, MX, NS or TXT. List NS and MX only at the apex. |
| values | Exact unordered set. Use absolute hostnames with or without the final dot. Include MX preference, for example `10 mail.example.test.`. Use `0 .` for null MX. TXT values are case-sensitive and concatenate all strings of each DNS record. |

Include apex NS, MX and TXT plus an apex or www web record. To check for stale IPv6 addresses, include the relevant AAAA set even when it should be empty. Empty arrays require an authoritative NOERROR response with the zone SOA and matching serial. NXDOMAIN fails the check. An alias should be checked as a CNAME, since the command never follows aliases or referrals.

## Compare

Set the variables below to IP literals for servers you administer or are authorized to verify. The command queries only the one to four distinct addresses provided on its command line. It accepts private IPs for isolated tests. Ports, server hostnames, loopback, multicast, link-local addresses and ranges are rejected.

```sh
/tmp/nakpanel-dns --expect "$ZONE_FILE" --server "$PRIMARY_IP" --server "$SECONDARY_IP"
/tmp/nakpanel-dns --expect "$ZONE_FILE" --server "$PRIMARY_IP" --server "$SECONDARY_IP" --json
```

Check the process exit status. JSON output includes an overall `ok` boolean and one check for every query made. A mismatch shows missing and unexpected values. TXT differences are redacted. The local input still contains the original TXT data.

| Exit | Meaning |
| --- | --- |
| 0 | All supplied endpoints matched every listed record set and the expected opening and closing SOA serial. |
| 1 | Mismatch, missing authority, wrong question or identity, malformed reply, timeout or unresolved DNS error. Hold the cutover and investigate. |
| 2 | Invalid input, flags or output error. Correct the call and rerun. |

The command sends nonrecursive UDP questions to port 53. A truncated UDP answer retries over TCP to the same IP. Each question has a two-second budget including fallback, configurable with `--timeout` from 100ms to 10s. The entire comparison has a two-minute deadline. If the opening SOA cannot be verified, that endpoint receives no further questions.

A pass covers only the selected records on the supplied IPs. Verify the actual registrar delegation, glue, DNSSEC trust chain, TTLs, cached records, independent nameserver availability, mail delivery and off-network reachability separately. The tool does not discover servers, assess redundancy or check unlisted records. A provider-generated SOA serial must be independently confirmed before updating the manifest.

## Optional Multipass fixture

After qualification, use an existing owned Multipass cell with an active primary `.test` zone that has web, nameserver, MX and TXT records. In GNU Bash 5 or newer, load that cell's trusted `run.env` and supply its exact domain.

```sh
source "$CELL_REPORT_DIR/run.env"
bash tools/dns/multipass.sh "$FIXTURE_DOMAIN"
```

The helper verifies the existing qualification ownership record and guest identity, reads one zone from PostgreSQL in a read-only transaction, then compares the selected rows with the guest's existing BIND server on its private IPv4 address. It removes its temporary manifest on exit. The helper uses the panel's stored desired records to test local convergence. Use a separately reviewed manifest for an external cutover.
