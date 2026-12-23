# 0116. Replacing the installation's secrets

- **Status:** Accepted
- **Date:** 2026-12-23
- **Refines:** [0008 Control-plane state in PostgreSQL](0008-control-plane-state.md)

## Context

The installer makes an installation's own secrets once, and nothing could change them after that. A
laptop with a copy of `.env` is lost, the file ends up in a repository or a ticket, an administrator
with a shell on the server leaves: whoever has the file, and a dump of the database, reads every
variable. `SERVERA_SECRET_KEY` could not simply be edited, as nothing in the database would open any
more.

## Decision

**One command on the server Servera runs on**, `/opt/servera/rotate-secrets.sh`, replaces them all. It
comes with every release the way `upgrade.sh` does. The part that works on the database is
`servera-server rotate-secrets`, in the image that runs.

| Secret | What happens |
|---|---|
| `SERVERA_SECRET_KEY` | every sealed value is opened with the old key and sealed with the new one |
| `SERVERA_DB_PASSWORD` | changed in the same transaction |
| `SERVERA_NODE_TOKEN` | the server's agent and the control plane start with a new one |
| `SERVERA_STORAGE_ADMIN_TOKEN`, `SERVERA_STORAGE_RPC_SECRET` | the storage starts with new ones; its data and the buckets' keys do not depend on them |
| `SERVERA_SETUP_TOKEN` | a new one |
| Sessions of browsers and paired apps | ended when asked to |

**The database changes in one transaction, and the password with it.** The database goes with the old
`.env` or with the new one, never with half of each, and a control plane that starts with the wrong
one cannot connect. So it can write nothing that is lost later. The control plane is stopped for it,
and the lock of ADR 0115 keeps it from running whoever starts its container.

**Cut off anywhere, it is run again.** The old `.env`, a dump and the new secrets are on the disk
before anything changes, under a name that says it is not finished. The transaction writes the
attempt's name into the database. The next run reads there whether it had been committed, and goes on.
Only when the database certainly did not change are the new secrets thrown away. A run that goes on with
`--sign-out` signs everyone out also when the first one had changed the database without it.

**It ends when the secrets are replaced, not when everything is well.** `upgrade.sh` refuses only while
`.env` and the database may differ, since the dump it falls back on would go with other secrets than
`.env`. Once the new `.env` is written and opens the database, a file in the folder says so, and updates
are possible again: with a control plane that does not start, one may be the repair. A storage or an
agent that does not come back is named at the end and is no failure. The storage is asked before anything
changes too, so that its trouble is not taken for the new secrets'.

**All or nothing also in what opens.** One value that does not open with the old key ends it before
anything changes, and the message names its row. Going on would make that value unreadable for good.

**A list of what is sealed, held by tests.** One test reads the columns from the schema, another finds
in the code every function that seals something. A new place that the list does not have fails both.
Sealed settings are found by their shape.

### What stays

- **Tokens of the other servers' agents, API tokens, invitations:** the database has only their
  SHA-256, which signs nobody in. **New Join Command…** replaces a server's token.
- **The recovery key** of the backups elsewhere: the copies there open with nothing else. It is only
  sealed anew.
- **The secret that signs automatic takeovers** (ADR 0033): databases and voters have to change it
  together, or a takeover is refused just when it is needed. It is of use only inside the mesh.
- **The key of a free `servera.run` name:** the names service has no way to change it. Moving to a domain
  of one's own gives the name back.
- **The token of a Cloudflare Tunnel's connector:** it belongs to the tunnel, and another tunnel has
  another. Replacing it here would take the addresses away in the middle of the run, so it is left to
  the person.
- **The keys of two-step sign-in:** they are in people's phones. They are only sealed anew.
- **What others gave** (GitHub, Cloudflare, registries, mail, the storage for backups) and the
  passwords of apps, databases and buckets. Only their owner can change them.

The script lists what is there of all this, and a test fails when a sealed setting is on no list.

## Alternatives considered

- **Two keys at once**, the old one for reading, until everything has been written anew: no moment
  without the dashboard, but every place that opens a value would have to know both, and the old key
  would stay in `.env` for as long as one value is left. The dashboard is away for about a minute, and
  apps are not.
- **A key that seals the key** (envelope encryption): replacing the outer one is quick, and does not
  help when the inner one may have been read with it.
- **A button in the dashboard:** the new secrets are written to a file only root has, and the
  dashboard is what stops.

## Consequences

- The visitor of a protected address is sent through the dashboard once more: its cookie was sealed
  with the old key.
- A backup of Servera's own database from before opens only with the old key, which stays beside the
  dump in `/var/lib/servera/rotate-secrets/` until a person deletes it. A new backup is made a few minutes
  after.
- What agents know of the home (ADR 0115) was proven with the key of then. A copy of an installation
  from before the secrets were replaced, brought back after a *later* move, does not recognize the newer
  home by it and does not stop by itself. The other servers refuse it all the same.
- An installation with a value that does not open, damaged or from a wrong restore, has to delete it
  first.
