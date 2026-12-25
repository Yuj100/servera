# 0111. Passkeys

- **Status:** Accepted
- **Date:** 2026-12-22
- **Refines:** [0034 Two-step sign-in, passwords, sessions and recovery](0034-account-security.md),
  [0095 Moving the installation's domains](0095-moving-the-installations-domains.md)
- **Refined by:** [0130 A passkey confirms risky steps](0130-a-passkey-confirms-risky-steps.md)

## Context

The dashboard controls every server and database. A password, and the code after it, can be typed
into a page that only looks like it. A passkey cannot: the browser gives it to the one host name it
was made for. ADR 0034 put passkeys off because they are tied to that name and hard to recover.
Both are still true, and both can be lived with as long as a passkey is never the only way in.

## Decision

1. **One more way in, never the only one.** Every account with a passkey has a password: adding one
   asks for it. So a lost device or a moved address locks nobody out, the recovery ways of ADR 0034
   stay as they are, and removing the last passkey never removes the last way in. An account that an
   identity provider made has no password and gets no passkeys.
2. **A passkey is both steps.** It is something one has, opened by a finger, a face or a PIN: user
   verification is required and checked, and no code is asked after it. A security key that cannot
   verify its user is refused. No attestation is asked for: who made the device decides nothing here.
3. **The address is the installation's, not the request's.** The passkey's host is the dashboard's
   name (`s.names()`), its origin `https://` and that name, or `http://` under `localhost`. Where the
   dashboard has a bare IP there are no passkeys. The page offers passkeys only when it stands at that
   very origin.

   **Under `localhost` the port is the request's.** A private installation (ADR 0099) answers on its own
   computer at `localhost` and at its name under `.localhost`, and one in a virtual machine there
   (`--panel-domain servera.localhost`) at that name, each on a port that the computer around it gives
   and changes: the installation cannot know it. There the request's `Host` says which of its names and
   which port it came to; another name is not believed. So another program on that computer can show a
   page at its own port, pass on a challenge and be signed in by whoever confirms there. This gives it
   nothing new: a browser sends the session cookie of `localhost` to every port of it, passkey or not.
4. **After a move the old ones do not work**, because the browser asks for a name the page no longer
   has. The dialog that moves the dashboard says so when there are any. They stay in the list with
   where they were made, count for nothing, and work again after **Move Back**.
5. **A challenge works once, for five minutes.** It is kept in memory, like the second step's
   (ADR 0034), and bound to the browser that asked: at sign-in by a random cookie (`__Host-`, HttpOnly,
   SameSite=Strict), when adding by the session. Any answer uses it up, a wrong one too. A restart
   forgets them; trying again is the cost.
6. **Nothing is told to somebody who is not signed in.** Asking for a challenge takes no email and
   names no passkey: the device offers what it has. An account's state (disabled, provider only) is
   told after the passkey was proven, as after a right password.

   **A passkey that is not known is one of two.** A host has no port for a browser, so it also offers what
   other programs at the same host made: at `localhost` those of the person's own projects. Ours are made
   for the random id of an account. Where that account exists, the passkey was removed: the answer says so
   (`passkey_removed`) and the page tells the browser to drop it. Any other is refused and left alone,
   since the browser would delete a passkey that is not ours.
7. **The limits that exist.** An answer counts among the ten sign-ins a minute per address; one that
   fails for a known passkey counts among the account's 20 in 15 minutes, and a full account is closed
   to passkeys as to passwords. Challenges are limited apart (60 a minute per address, or per /64 of
   IPv6), because every opened sign-in page asks for one and must not use up the sign-ins. At most 20,000
   wait, the oldest goes first; those for adding a passkey, which cost a password, wait apart from them.
   Somebody with very many networks can still push out waiting sign-ins: the password then works.
8. **What closes the password closes the passkey**: a disabled account, and "providers only" for
   everyone but administrators (ADR 0065). Otherwise someone the identity provider shut out would
   still come in.
9. **A counter that goes backwards is refused.** Synced passkeys report 0 every time and are not
   counted. One that counts and comes with a number that is not higher may have been copied: the
   sign-in is refused, the Activity Log says so, and the passkey stays until its owner removes it.
   The new count is written only where it is higher, so two answers at once cannot both pass.
10. **Adding and removing ask for the password** (and a code), with the check that turning two-step
    sign-in off uses. (Removing also takes a passkey since [ADR
    0130](0130-a-passkey-confirms-risky-steps.md).) Adding needs a dashboard session, since only a
    browser can. Removing works in a paired app too. An API token can do neither. Changing the
    password, or turning on two-step sign-in, leaves the passkeys: they are the person's own in most
    cases, and the password dialog says that they keep working. Adding, renaming and removing are in
    the Activity Log with the passkey's id, so a passkey can be followed through its names.
11. **Removing a passkey signs out the browsers it signed in** (`sessions.passkey_id`), except the one
    that removes it: a passkey is removed because a device is gone.
12. **Recovery on the server removes every passkey of the account**, in `reset-password` and in
    `reset-two-step`: both are for an account that somebody else may hold, and a passkey that person
    added, or has on the stolen phone, would outlive the new password. The change, the passkeys, the
    sessions and the tokens go in one transaction on the account's row. Adding a passkey waits for
    that row and then looks whether its session still lives, so none slips in beside it. Somebody
    whose device was stolen and who knows the password needs neither: they remove that one passkey
    in Settings.
13. **What the one list counts.** "Your account has no second step" is about administrators with
    neither two-step sign-in nor a passkey *that works at the present address*. A password alone still
    opens an account with a passkey, so this is less than a second step: it stops the usual loss, a
    password typed into a wrong page, because none is typed any more. Whoever wants the password closed
    as well turns on two-step sign-in beside it; nobody is nagged about it.

The checks of the specification are done by `github.com/go-webauthn/webauthn`, pinned. Answers a client
adds to extensions nobody asked for are ignored, as the specification allows: password managers send
them. The page uses the browser's own API and no library.

## Refused

- **Accounts with passkeys only.** The address of an installation moves, and a self-hosted server has
  no support desk that lets people back in.
- **Related origins** (`/.well-known/webauthn` at the old name, so that old passkeys work at the new
  one): it holds only while the old name is served, not in every browser, and a name that was given up
  can become someone else's.
- **Showing the button only where a passkey exists.** On an installation with one account that would
  tell a stranger that it has one.
- **A passkey in place of the password to confirm risky changes.** Later, if people ask: it is a second
  mechanism, and a passkey that may add another passkey is hard to take back. They asked:
  [ADR 0130](0130-a-passkey-confirms-risky-steps.md) takes it for all but three steps, adding a passkey among them.

## Consequences

- Migration 00077 adds the table `passkeys` and a nullable column on `sessions`. The release before
  works on that schema; it offers no passkeys, and people sign in with their password.
- A session begun with a passkey is an ordinary one: it slides for 30 days at a time and ends after 90.
- `scripts/passkey-test.mjs` goes through the real pages with a hidden Chrome and a virtual
  authenticator.
