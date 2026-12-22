# Your account

**Settings → You** ([ADR 0034](../adr/0034-account-security.md)). The dashboard controls every
server, database and secret of the installation, so its sign-in is worth a second step.

You sign in with your email address, or through an identity provider when the installation has one:
each has a row here, such as **Sign In with Google**, with **Connect**
([Signing in with an identity provider](sign-in.md)). An account that a provider made has no password
and no two-step sign-in here: the provider looks after both.

## Your name and picture

The first row opens both. The people in your workspaces see them in People, in the Activity Log and
on invitations, on the dashboard and in the apps.

**Choose Picture…** takes any image and crops it to a square from its center; without one, your
initials stand there, and **Remove** brings them back. In the iPhone and Mac apps, tap the circle
beside your name ([ADR 0084](../adr/0084-a-persons-picture.md)). An API token cannot change either
(`PATCH /api/v1/me`, from a dashboard session or the Servera app).

## Two-step sign-in

After the password, a six-digit code from an authenticator app on your phone (1Password, Google
Authenticator, Authy, Bitwarden, Microsoft Authenticator…).

1. Turn on **Two-step sign-in** and scan the QR code with the app. **Enter Key by Hand** shows the
   key instead (time-based, 6 digits, 30 seconds); on a phone, **Open Authenticator App** passes it
   on. The QR code is drawn on your server: the key never goes to a QR service.
2. Enter the code the app shows.
3. **Save the ten recovery codes** (Copy or Download). Each signs you in once when the phone is not
   at hand; they are shown only now. Keep them in a password manager or on paper, not on the server.

Turning it on signs out every other browser. From then on, signing in asks for the code after the
password; six digits sign in without a click. **Use a Recovery Code** takes one of the ten instead.
A code works once, and wrong codes count toward the account's sign-in limit (20 failures in
15 minutes) like wrong passwords.

**Recovery codes** makes ten new ones (the old ones stop working), and says so when three or fewer are
left. Turning two-step sign-in off goes back to a password alone. Both ask for the password and a
current code or a recovery code, and are in the Activity Log.

What it covers: signing in to the dashboard, and so `servera login`, which is approved in a signed-in
browser or on a paired phone. **API tokens are not asked for a code**: a token is a secret you created while signed in,
limited to the projects and role you chose, and revocable under **Agents and Tokens**
([API tokens](api-tokens.md)). A token cannot change how the account signs in.

An administrator without it is reminded once there is a project ([Is everything fine?](needs.md)).

## Password

At least 12 characters. **Password** asks for the current one and signs out every other browser.

## Where you are signed in

Every browser and every paired app that is signed in as you: this one first, the others with when they
were last here. The ⋯ menu of each says its address or its model and since when, and has **Sign Out**;
the menu of this one has **Sign Out Everywhere Else**, which ends the browsers and the apps. **Connect
iPhone or Mac** pairs an app ([The iPhone and Mac apps](phones.md)).

Agents, computers with the CLI and tokens are not in this list: they are under **Agents and Tokens**
([API tokens](api-tokens.md)), and keep working.

## In the Servera app

The iPhone and Mac apps show the same settings under **Settings → You**. Changing the
password or setting up two-step sign-in first asks for your password, and a code when two-step
sign-in is on; the app may then change them for ten minutes. The same goes for backups and sign-in
providers ([ADR 0079](../adr/0079-paired-apps-confirm-the-password.md)). **Sign Out Everywhere Else**
in the app signs out every browser; a single app is signed out as [its guide](phones.md#sign-an-app-out)
says. An account that signs in only through an identity provider has no password to confirm, and uses
the dashboard.

## Locked out

The sign-in page has the command with your address in it: **Forgot it?** after a wrong password, and
**Lost Your Codes?** under **Use a Recovery Code**. It runs on the control plane's server (whoever can
run commands there already has the server and its secret key, so this opens nothing new):

```bash
# Lost the phone and the recovery codes: two-step sign-in off, signed out everywhere.
docker exec servera-server servera-server account reset-two-step you@example.com

# Forgot the password: a new random one is printed once; change it after signing in.
docker exec servera-server servera-server account reset-password you@example.com
```

The second one also gives a password to an account that never had one: an administrator who signs in only
through an identity provider needs it to update Servera or to change its address.

Both are in the Activity Log. There is no reset by email: an installation has no mail server it can
count on.

## Tests

```bash
scripts/two-step-test.sh   # setup, sign-in with codes and recovery codes, replay, tokens,
                           # password change, sessions, and both server commands
```
