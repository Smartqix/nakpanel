# Phase 8.5 · Account security

Open **Account security** from the sidebar lock, command palette or Tools & Settings.
The signed-in account owns all changes. Leave Support View before opening the page.

## Enabling passkeys

Apply migration `20261219000085_account_security.sql` and configure
`NAKPANEL_PUBLIC_URL` with the trusted HTTPS panel origin, including any nonstandard
port, for example `https://panel.example.com:7443`. Restart the panel after changing
this setting. It also controls customer SSO links. Do not derive it from request headers.
Use a stable DNS hostname. Changing the hostname can require registering new passkeys.
Without a configured HTTPS DNS origin, or when visiting another address, password
and authenticator sign-in remain available. The local test uses HTTPS localhost.

1. Confirm the account password in **Account security**. The authorization lasts
   10 minutes and applies only to that session. A new sign-in or delegated SSO
   session alone does not authorize passkey or session changes.
2. Name the device and select **Add passkey**. Verify with a device PIN,
   biometrics or a security key. Each account can register up to ten passkeys.
   Use a browser with WebAuthn JSON support and a discoverable credential.
3. Choose **Sign in with a passkey** at the same panel address. If two-factor
   authentication is enabled, enter the authenticator or recovery code as usual.
4. Check the session list to see browser, IP address, start time and expiry.
   End a specific other session or sign out all other sessions. Removing a
   passkey signs out all other sessions and clears pending second-factor
   challenges. It does not delete a credential from the local device.

## Recovery

Use a password and the existing second factor if a device is lost. A separate
operator command removes all registered passkeys, pending sign-ins and sessions
for the named account. It asks for confirmation unless given `--yes`.

```sh
panelctl user remove-passkeys EMAIL
```

It preserves the password, role, TOTP secret and recovery codes. The existing
`panelctl user set-password` command does not remove passkeys. Use both commands
when both password and device access need to be revoked. Passkey operations,
session revocations and sign-in attempts appear in the audit trail.

## Local verification

Use a disposable PostgreSQL database and a local Playwright installation.
Set `NODE_PATH` to its node_modules directory if needed. Set `NP_CHROME_BINARY`
when using a system Chrome build. The browser test accepts only a loopback TLS
fixture and uses a virtual CTAP2 authenticator.

```sh
NAKPANEL_OPERATIONS_TEST_DSN='host=localhost dbname=nakpanel_test' \
NAKPANEL_PASSKEY_BROWSER=1 go test ./internal/control/http -run '^TestPasskey' -count=1 -v
```

The tests cover wrong origins, missing CSRF, expired or consumed ceremonies,
authorization and account boundaries, registration, TOTP after passkey sign-in,
session revocation, passkey removal, rejected replay and operator recovery.
They do not qualify physical security keys, browser synchronization between
devices, hosted installations or live accounts.

### Device review

The account overview links directly to authentication, passkeys and sessions.
With a confirmed password, use **Rename** to change a device label. Renaming
does not replace the device credential or revoke sessions. The registration
limit is ten passkeys per account. Session timestamps, including the last
recorded activity, use UTC. The browser and IP are hints for recognizing a
session. End any sessions you no longer use.
