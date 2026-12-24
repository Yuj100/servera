# 0128. Administrators of the installation

- **Status:** Accepted
- **Date:** 2026-12-25
- **Refines:** [0042 Workspaces](0042-workspaces.md), [0073 Groups, SCIM and SAML](0073-groups-scim-and-saml.md)
- **Relates to:** [0065 Sign-in with an identity provider](0065-sign-in-with-an-identity-provider.md),
  [0079 Paired apps confirm the password](0079-paired-apps-confirm-the-password.md), [0111 Passkeys](0111-passkeys.md)

## Context

The installation's administrator is a property of the user (`users.admin`, ADR 0042), and every check reads
it. Nothing could set it but the first account's creation. A team with one administrator depends on one
person for every update, server and backup destination. When that person is away, somebody signs in as them
or uses the database on the server.

## Decision

1. **Settings → People → Administrators** lists them, for administrators only. One can add anybody who has
   an account, and remove anybody, themselves included. There is one level: an administrator can do everything
   on every server, and add and remove others. An invitation never makes one.
2. **Only a person can do either.** It takes a dashboard session or a paired app that has just confirmed its
   password (ADR 0079), never an API token. Adding also takes the password in the dashboard, and the second
   step where it is on: a browser left open must not be enough to give the installation away. Removing takes
   nothing back that cannot be given again, and needs only the session.
3. **One administrator who can sign in without a provider always remains:** active, with a password or a
   passkey for an address the dashboard has now. A provider that fails or is set up wrong locks everybody else
   out. The check and the change are one transaction that locks the administrators' rows, so two people who
   remove each other at the same moment cannot leave none.
4. **SCIM may deactivate an administrator**, which ADR 0073 refused, under the same rule: somebody who leaves
   the organization must not keep its servers. Deactivating takes the role too, and activating again does not
   give it back. For the last one the provider gets an error, as before.
5. **At once.** The flag is read with every request, so there is no session to end.
6. **Everybody who runs the installation hears of it.** Both are in the Activity Log, and a new platform event,
   `platform.administrators`, reaches the administrators' phones and the installation's channels. A migration
   subscribes those that already hear of Servera's own backup.
7. **`servera-server account make-admin <email>`** does it on the server, for when no administrator can. Whoever
   runs it has the server and its secret key, so it opens nothing new. It is in the Activity Log, and sends no
   alert.

## Alternatives considered

- **An administrator role in every workspace, or owners of the first one.** ADR 0042 moved away from that:
  who may see projects and who may change servers are different questions.
- **Levels, such as somebody who may only update.** Whoever can add a server or read the backups can reach
  everything on them. A level below that would promise a boundary that is not there.
- **Two-step sign-in as a condition.** An administrator without it is already reminded of it, and the first
  one does not need it either.
- **Administrators from a provider's group.** The provider could then give itself the servers. It can come
  later, as a decision of its own.

## Consequences

- An administrator who has no password cannot add anybody in the dashboard: they confirm with the password.
  `account reset-password` gives them one.
- An administrator can remove the person who set Servera up.
- An older version ignores nothing here: the column is the same, and the event is only one more name.
