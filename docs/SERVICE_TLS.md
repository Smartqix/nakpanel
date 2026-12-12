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

## Trusted Service Certificates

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

### Domain webmail setup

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
