# Local SMTP, Mail TLS and FTPS

Nakpanel can submit notifications through its own Stalwart server. SMTP relay
configuration in Tools & Settings is optional; leave it blank for direct delivery.
The panel's notification sender is configured separately in the root-owned,
`0600` `/etc/nakpanel/panel.env` systemd environment file:

```ini
NAKPANEL_SMTP_HOST=mail.example.com
NAKPANEL_SMTP_PORT=587
NAKPANEL_SMTP_TLS_MODE=starttls
NAKPANEL_SMTP_USERNAME=notifications@example.com
NAKPANEL_SMTP_PASSWORD=<dedicated-mailbox-password>
NAKPANEL_SMTP_FROM=notifications@example.com
```

Enable mail in the hosting plan and synchronize the subscription before creating
the mail domain and notification mailbox. Do not use the panel administrator
password or Stalwart management credential for SMTP. Recipient mailboxes and
mail aliases remain subscription-scoped. Panel SMTP acceptance is not proof of
delivery: check Stalwart's remote delivery response and the recipient inbox.

## Automatic website and service certificates

### Websites

Allow TLS in the service plan. Keep **Secure with free SSL** selected when
creating a website or subscription. Publish all enabled names, including
`www` if selected. Every public A and AAAA address must serve the challenge
on port 80. Setup enables the HTTPS redirect after installation. It waits
up to 15 minutes for provisioning and DNS. With automatic renewal enabled,
the six-hour maintenance sweep retries failed initial requests during the
first seven days. Use **Website → SSL/TLS** to retry sooner or inspect the
certificate served locally. Installed ACME certificates enter renewal
during their final 30 days. Custom uploads remain operator-managed.

### Shared mail and webmail

For automatic issuance, reserve dedicated names that no website or existing
virtual host uses. Point both names at this server. Configure **Tools &
Settings → Mail server settings** with the same mail hostname. In both
`/etc/nakpanel/agent.env` and `/etc/nakpanel/panel.env` set the following
values, replacing the examples with the operator’s names.

```ini
NAKPANEL_AUTO_SERVICE_TLS=true
NAKPANEL_MAIL_TLS_HOSTNAME=mail.example.com
NAKPANEL_WEBMAIL_TLS_HOSTNAME=webmail.example.com
```

Omit the webmail hostname for mail-only hosting. Leave external webmail
certificate paths unset and disable any other certificate deployment hooks
targeting these listeners before enabling this mode. Restart the agent and
panel. This opts into ACME issuance and the CA’s terms. The agent uses the
configured ACME directory and contact email. It creates a separate service
account key, challenge directories under `/var/lib/nakpanel-acme/services`
and server blocks in `/etc/nginx/conf.d/nakpanel-service-<hostname>.conf`.
The agent refuses a registered website name or a conflicting site configuration.
An existing installation using external certificates can continue using the
manual procedure below.

The agent checks on startup and every six hours. DNS and HTTP challenge
delays retry after 15 minutes. Orders are cached under
`/etc/nakpanel/service-tls/acme/<hostname>`. Renewal begins during the last
third of the lifetime, capped at 30 days before expiry. Stalwart uses its
private copies in `/etc/stalwart/tls`. Nginx uses the webmail live pair in
the service directory. A certificate change can interrupt mail connections.
Failed activation restores the previous live pair and web server configuration.
FTPS uses the separate procedure below.

Enable mail and webmail in each applicable service plan and configure
Roundcube on the customer domain. The operator’s shared login is created
by the agent. The panel exposes the link only after verifying the HTTPS login,
IMAP and SMTP STARTTLS. **Tools & Settings → SSL/TLS certificates** and
**Mail server settings** show the latest checks, expiration dates and
hostname mismatches. Check `journalctl -u nakpanel-agent` for issuance
errors. A request for automatic issuance in the panel does not prove the
agent is running with matching settings.

### Verification on an authorized disposable Ubuntu 26.04 VM

1. Use unique DNS names and a test ACME server whose CA is trusted on the
   VM and the test client. Set `NAKPANEL_ACME_DIRECTORY_URL` on the agent.
   Keep production credentials and domains out of the test.
2. Enable the settings above. Create a website with automatic SSL and an
   entitled mail domain. Verify that a wrong DNS address delays issuance.
   Correct DNS, let the jobs run, and check the website redirect and
   **Check served certificate**.
3. Check `nginx -t` and the login page and redirect with
   `curl -I http://webmail.example.com/` and `curl -fsS https://webmail.example.com/`.
   Verify all three mail listeners with the test hostname.

   ```sh
   openssl s_client -connect mail.example.com:993 -servername mail.example.com -verify_hostname mail.example.com -verify_return_error </dev/null
   openssl s_client -connect mail.example.com:465 -servername mail.example.com -verify_hostname mail.example.com -verify_return_error </dev/null
   openssl s_client -connect mail.example.com:587 -starttls smtp -servername mail.example.com -verify_hostname mail.example.com -verify_return_error </dev/null
   ```

4. Restart the agent and confirm there is no additional order for an
   unexpired pair outside the renewal window. Use a short-lived test
   certificate to exercise renewal. Confirm the served serial changes,
   check the panel again after five minutes and test a real mailbox login.
   Verify a tenant with webmail disabled sees no login link. Verify an
   unrelated existing website retains its certificate and content.

## External service certificates and FTPS

Publish the mail and FTPS hostnames before requesting certificates. Use a
root-managed HTTP-01 webroot on port 80, outside tenant-writable directories.
Install these helpers and timer units from the repository:

```sh
install -m 0755 deploy/install/sync-service-certificates.sh /usr/local/libexec/nakpanel/sync-service-certificates
install -m 0755 deploy/install/import-service-certificate.sh /usr/local/libexec/nakpanel/import-service-certificate
install -m 0644 deploy/systemd/nakpanel-service-cert@.* /etc/systemd/system/
systemctl daemon-reload
```

For a Certbot lineage, configure this deployment hook (replace the example name
and lineage with the actual values):

```sh
/usr/local/libexec/nakpanel/import-service-certificate mail.example.com /etc/letsencrypt/live/nakpanel-services
systemctl enable --now nakpanel-service-cert@mail.example.com.timer
```

The import verifies hostname coverage, trust, expiry and matching keys before
updating the root-owned source under `/var/lib/nakpanel/certs/<hostname>`.
Synchronization installs private copies in `/etc/stalwart/tls` and
`/etc/nakpanel/service-tls/<hostname>`. It probes the served IMAPS, submission and
active FTPS certificates, and restores previous files when activation fails.
Certbot renews its lineage; the deployment hook imports renewals and the timer
checks consumer convergence. The panel's existing hostname certificate timer is
independent. Validate renewal with `certbot renew --dry-run`.

## Hosting Access

### Domain webmail setup with external certificates

Mail service and webmail are separate settings, as in
[Plesk's webmail setup](https://support.plesk.com/hc/en-us/articles/12377287661719-How-to-install-and-manage-webmail-in-Plesk).
Roundcube is installed by Nakpanel, but an administrator must allow webmail in
the subscription's service plan or policy. Enabling a mail domain or creating a
mailbox does not configure its webmail host.

Use a single operator-owned site such as `example.com` for the shared
login. Reserve and publish `webmail.example.com`, obtain its trusted
certificate and configure the settings below. Enable webmail on that site
first to create the TLS virtual host. Keep the provider site active and
under operator control. Enable webmail on each entitled customer domain
to offer the same shared login. Users sign in with their full email
address and mailbox password.

For Certbot's nginx authenticator, retain an enabled renewal timer and a
deployment hook that runs `nginx -t` before reloading nginx. Test renewal with
`certbot renew --dry-run --cert-name <lineage>`. Verify the public HTTPS login
page and HTTP-to-HTTPS redirect separately: a provisioning job completing is
not proof that public DNS and HTTPS are ready. Preserve existing DNS records,
mailboxes and mailbox passwords during setup.

Configure `/etc/nakpanel/agent.env` with:

```ini
NAKPANEL_FTPS_PUBLIC_ADDRESS=<server-public-IP>
NAKPANEL_FTPS_TLS_CERT=/etc/nakpanel/service-tls/mail.example.com/fullchain.pem
NAKPANEL_FTPS_TLS_KEY=/etc/nakpanel/service-tls/mail.example.com/privkey.pem
NAKPANEL_MAIL_TLS_HOSTNAME=mail.example.com
NAKPANEL_WEBMAIL_TLS_HOSTNAME=webmail.example.com
NAKPANEL_WEBMAIL_TLS_CERT=/etc/letsencrypt/live/nakpanel-webmail/fullchain.pem
NAKPANEL_WEBMAIL_TLS_KEY=/etc/letsencrypt/live/nakpanel-webmail/privkey.pem
```

Set the **same two hostnames** in `/etc/nakpanel/panel.env`. Certificate
and private key paths belong in the agent configuration only.

```ini
NAKPANEL_MAIL_TLS_HOSTNAME=mail.example.com
NAKPANEL_WEBMAIL_TLS_HOSTNAME=webmail.example.com
```

Restart `nakpanel-agent` and `nakpanel` after updating their environments.
Reconfigure webmail for existing domains so the generated Nginx files
and Roundcube settings are current. The exact shared hostname serves
HTTPS. Other managed HTTP webmail hosts redirect to the shared root.
Without a shared host the generated HTTP endpoint returns 503.
Roundcube requires trusted peers on local IMAPS 993 and SMTP STARTTLS 587.

Every five minutes the panel checks the shared HTTPS login and both
mail endpoints. Failed checks remove the link and trigger a maintenance
incident. Success expires after ten minutes. This check sends no mailbox
password. Verify a real mailbox login, send and receive separately.
Preserve `/etc/letsencrypt` and service TLS material during recovery.
The whole-server backup includes these paths when present.

FTPS requires its plan permission, `ftps_enabled`, and an account allowance.
Create a primary subscription account or domain-scoped account through the
Access workspace. Use **explicit TLS on port 21**, including encrypted data
connections, and passive ports **49152–49252**. Plain FTP and anonymous access are
not supported. Generated active FTPS services are enabled at boot; disabling the
last account removes the service and boot link.

## Reboot Verification

Before reboot, verify a fresh PostgreSQL/MariaDB, configuration, certificate,
hosting-file and stopped-Stalwart data backup. Wait for mutation jobs to drain,
check nginx configuration, quota mount flags, SSH firewall access, enabled
services and renewal timers. After reboot, confirm the boot ID changed, all
required units recovered, the failed-unit list is empty, TLS is trusted, and
database/hosting intent remains intact. Exercise SMTP/IMAP authentication,
notification delivery, FTPS upload/download and confinement, PHP, databases,
backup/restore and ownership denial again.

For direct Internet mail, configure matching forward/reverse DNS at the server
provider, plus MX, SPF, DKIM and DMARC. Delivery to one mailbox does not establish
reputation or guarantee acceptance by every recipient provider.
