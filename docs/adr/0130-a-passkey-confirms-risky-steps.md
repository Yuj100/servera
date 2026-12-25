# 0130. A passkey confirms risky steps

- **Status:** Accepted
- **Date:** 2026-12-25
- **Refines:** [0111 Passkeys](0111-passkeys.md) (its last refusal, and item 10),
  [0079 Paired apps confirm the password](0079-paired-apps-confirm-the-password.md)

## Context

A passkey signs in without a password and a code (ADR 0111). Every step that a stolen browser must not be
able to do still asked for both: updating Servera, moving its address or its home, adding an administrator,
turning two-step sign-in off. So whoever signs in with a finger still had to know a password, and typed
it into a page, which is what a passkey is there to end. ADR 0111 left this for later, if people ask. They did.

Its worry was that a passkey that may add another passkey is hard to take back. That is about three steps,
not about all of them.

## Decision

1. **A passkey confirms whatever the password and the code confirm.** It is both steps when it signs in, so
   it is both here. `confirmIdentity` takes one value with the password, the code and the passkey: a new
   step that asks who it is takes all three without doing anything for it.
2. **Three steps keep asking for the password**: changing the password, changing the email address and adding
   a passkey (the last two for a code as well). They change the ways into the account. Somebody who holds an unlocked
   device, or a passkey that its owner is about to remove, must not make the account theirs for good. Their
   requests have no room for a passkey, and a test holds the list of both kinds.
3. **One answer confirms one request.** It is sent with it and spent by it. Nothing is open afterwards, as
   after a password.
4. **It has to be good enough to sign in with**: the same check, not a copy of it. The passkey is this
   account's and this address's, its user was verified, its counter went forward, the account may use its password
   (ADR 0065), and a failure counts among the account's 20 in 15 minutes. The challenge works once, for five
   minutes and for the session that asked. Challenges for confirming wait apart from those for signing in and
   for adding: an answer to one kind is none to another. Here the browser is told which passkeys it may use,
   since the person is signed in.
5. **The password always stays possible.** The dialog shows no fields where a passkey confirms; its own
   button asks the browser. **Use Password Instead** brings the fields. `confirmsWithPasskey` on `GET /me`
   says whether a passkey would work for this caller, at this address. A page that still stands at the old name
   after a move, or at a bare IP, is told no: the browser would refuse the present name there.
6. **A paired app confirms in the browser.** The system gives an app only the passkeys of addresses that its
   maker wrote into it, and an installation has its own. So the app opens the dashboard's page `/confirm` in
   the system's browser sheet, bound as OAuth binds an app that signs in there (PKCE, RFC 7636):

   - the app keeps a random secret and sends its hash to `POST /me/confirm/browser`; it gets the page's
     address, with a request that works once, for five minutes;
   - the page needs no session. It says which device asks and asks for a passkey of that device's account;
   - it goes back to `servera://confirmed` with a code. `POST /me/confirm` takes the code with the secret and
     from the same token, once, for two minutes, and opens the ten minutes of ADR 0079. The passkey still has to
     be there: one that was removed meanwhile opens nothing.

   A link sent to somebody else confirms nothing for the sender: the code goes to the device where the page
   was open, and is worth nothing there. An app has one such request at a time; a new one ends the last. They are in
   memory: a restart forgets them, and the app begins again.
7. **Ten minutes are ten minutes for every step of the app.** Requests that carry the password themselves
   (updating, turning two-step sign-in off, …) take none from an app that confirmed, except the three above.
   Without either they answer `403` with `confirm_identity`, as the other settings do. A password that is
   sent is always checked, so the apps of today work as they did. An open confirmation does not open the next one.

## Refused

- **A few minutes without questions in the browser** after a confirmation. A session cookie that was
  copied would have them too. One touch is cheap enough to ask for each time.
- **Associated domains for the apps**, so that they use the passkey themselves: they name fixed addresses
  in a signed app, and every installation has its own.
- **Any of the account's passkeys for an app's request**, wherever it was made: only addresses that the
  dashboard has now are opened. One under `localhost` is opened only by an app that reaches Servera there,
  as another device's `localhost` is another computer.

## Consequences

- No migration.
- Somebody with an open session and an unlocked passkey can now update Servera or add an administrator
  without knowing the password. They could already sign in with that passkey. They cannot change its
  password or email address, or add another passkey. They can turn two-step sign-in off and set it up again as their
  own, since setting it up asks an open session for nothing (ADR 0034). That shuts the owner out until recovery on
  the server, which also removes the passkeys.
- Under `localhost` another program's page can pass on a challenge (ADR 0111, item 3), and so have a step
  confirmed by whoever gives it a passkey there, as it could ask for the password. The guide says to confirm only
  on a page one opened oneself.
- A passkey that was removed, or an address that moved, falls back to the password by itself.
- `scripts/passkey-test.mjs` confirms an update and an app's request in the real pages.
