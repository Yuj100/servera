# 0079. A paired app reaches the dashboard-only settings after confirming the password

- **Status:** Accepted
- **Date:** 2026-12-18
- **Amends:** [ADR 0072](0072-internal-security-review.md) (item 4),
  [ADR 0075](0075-iphone-app-and-push-relay.md) (pairing)
- **Refined by:** [0130 A passkey confirms risky steps](0130-a-passkey-confirms-risky-steps.md): an app also
  confirms with a passkey, in the browser, and its ten minutes also cover the requests that carry a password

## Context

Some settings took only a dashboard session, and refused every token:

- the account's own security: password, two-step sign-in, recovery codes, sessions, name;
- where backups go, and the recovery key that opens them;
- sign-in providers, the sign-in policy and SCIM tokens (ADR 0072, item 4: an administrator's API
  token could add a provider that vouches for any address, and sign in as anyone);
- pairing a device, and starting an upgrade.

The iPhone app and, now, the Mac app (ADR 0075) use a **device token**, so these settings could not
be in the apps. The Mac app is meant to do everything the dashboard does, and an account that signs
in only through an identity provider could not pair a Mac at all: the dashboard gave the pairing
code only as a QR code.

A device token is not an API token. A person makes it by pairing from a signed-in dashboard, it lives
in the device's Keychain behind its passcode, and it is revoked with the account's sessions. It is
also long-lived and on a device that can be lost or picked up unlocked. So it is not the same as
someone at the dashboard who has just signed in.

## Decision

A device token gets the dashboard's access to these settings in two steps.

- **Settings that check the password themselves, or give nothing away, take a device token as they
  are.** These are reading the account's security, changing its name, signing out sessions,
  turning two-step sign-in off and making new recovery codes (both already ask for the password and
  a code), accepting or declining an invitation, marking the recovery kit saved, reading an SFTP
  host key, and starting an upgrade (it asks for the password and a code).
- **The rest need a confirmation.** These are changing the password, setting up two-step sign-in,
  the backup destination and recovery key, sign-in providers, the sign-in policy, SCIM tokens and
  pairing another device. The app sends the password, and the code when two-step sign-in is on, to
  `POST /me/confirm`. The check is the one used for turning two-step sign-in off (`confirmIdentity`),
  under the same per-account limit on failures. The token is then confirmed for **ten minutes**:
  `api_tokens.confirmed_at`, per token, so confirming on one device confirms no other.
- Unconfirmed, these settings answer `403` with `code: "confirm_identity"`. The app asks for the
  password and sends the request again.
- **Other API tokens are refused as before**, unrestricted ones too. ADR 0072's reason stands for a
  script's token. A device token that confirmed has passed the same checks as a sign-in, password
  and second step, a moment ago.
- An account with no password (identity provider only) cannot confirm. `POST /me/confirm` answers
  `409` and says to use the dashboard. For pairing, the dashboard's dialog now also gives the link:
  **Open on This Mac** opens it in the Mac app, and **Copy Link** copies it for the app on another
  machine.
- A device paired from an app expires no later than the app's own token, as a CLI sign-in approved
  on a phone already does (ADR 0072, item 6: the 30-day ceiling of an identity provider's session
  carries over).
- From an app, **Sign Out Everywhere Else** ends every dashboard session. Paired apps are unpaired
  one by one, as before.

## Consequences

- The apps can cover everything the dashboard does. Only an identity-provider-only account still
  needs the dashboard for these settings, and it cannot change them from a device anyway: its
  password and second step are the provider's.
- Someone who takes an unlocked phone gets the projects (as before), but not the account's sign-in,
  the backups' key or the installation's sign-in providers without the password. Ten minutes after
  a confirmation the window is closed again.
- A lost device is still dealt with by unpairing it, or by a password or two-step reset, which
  revokes every token (ADR 0072, item 7).
- The window is in the database, so it survives a control-plane restart or a takeover. A revoked
  token's confirmation goes with its row.
