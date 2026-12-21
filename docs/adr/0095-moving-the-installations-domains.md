# 0095. Moving the installation's domains

- **Status:** Accepted
- **Date:** 2026-12-21
- **Refines:** [0094 A free name for every installation](0094-a-free-name-for-every-installation.md),
  [0061 Wildcard domains](0061-wildcard-domains.md)

## Context

An installation answers to two names chosen at install: the dashboard's (`SERVERA_PANEL_DOMAIN`) and
the one apps get theirs under (`SERVERA_BASE_DOMAIN`). They were read from `.env` at start. Changing
them meant editing `.env`, and nothing followed: every generated app name was stored under the old
domain and broke, the other servers dialled the old dashboard name forever, and every link,
webhook and identity provider still named it. A free name under `servera.run` (ADR 0094) is only
worth handing out if the way off it is safe.

Three designs were drawn up independently (risk first, the person first, the smallest change) and
judged against the code; this is the one that came out of that, trimmed to what leaves nothing
broken.

## Decision

1. **The names live in the settings table** (`installation_domains`). The env pair seeds them on the
   first start and is remembered as the seed. While the env says what it seeded, the stored pair
   wins (an installer re-run without new domains changes nothing). An env that names another pair
   (an edit, `install.sh --panel-domain`) **stages a move** like the dashboard does; it switches on
   its own once proven, never before (nor before a confirmation in the dashboard when identity
   providers must learn a new dashboard address); a cancelled one is not staged again, and one the
   env stops asking for is dropped. Once it moves, the env's pair is the seed, so a later move in
   the dashboard survives restarts.
2. **One snapshot.** Every read goes through `s.names()`, an immutable value swapped in one step
   and never for an older version; a test fails on any read of the configured pair elsewhere. Every
   change locks the setting row first, then changes domain rows, in one transaction.
3. **Prove, then switch once.**
   - *Stage:* the new dashboard name, and when the apps domain changes one random
     `servera-check-*` name under it (only the wildcard record answers it), are routed to the
     dashboard next to the current names.
   - *Prove:* the control plane asks each new name, through public DNS and with a verified
     certificate (Caddy's own CA in `internal` mode), for an HMAC of a random challenge under the
     move's key. Only this installation can answer. A proof is valid for ten minutes.
   - *Commit* (the owner's password and two-step code): one transaction switches the setting and
     renames every name under the old apps domain, generated or made by an administrator, to the
     same labels under the new one, keeping the old name in `domains.previous_hostname`. A rename
     onto a name in use is refused before anything moves, checked again at the commit, and so is a
     switch that would hand a service one of Servera's own names; a deferred trigger with advisory
     locks keeps every name either current or previous, once. The switch records which domains it
     left alone on either side (ids, not times: the database's clock and the server's need not
     agree), and every 20 seconds until the old names are retired it moves on any name generated
     under the old apps domain from names read just before the switch.
4. **The old names keep working until retired.** The edges serve each previous name with its
   domain's settings (sign-in, rate limit, sleep), the dashboard's old name and `s3.` of the old
   apps domain; edges asking about a previous name find its domain; nobody else can take it, nor a
   name under the old or the staged apps domain, nor `s3.`/`tcp.` of either. On the dashboard's old
   name the API, the agents' connections, webhooks, installers and identity providers' callbacks
   are served as before, and a person's pages are sent to the new name (307, not cached: a move
   can be undone).
5. **Servers follow.** The control plane records the host each agent connected through. An agent
   that came in through a dashboard name is told the dashboard's address in its desired state:
   after a move the new one, with the old as fallback. It asks the new address who it is with its
   node token (`GET /api/agent/whoami`), and only on the right answer remembers it
   (`/var/lib/servera/server-url.json`, mode 600, ignored once the `.env` changes) and reconnects
   there; a failed check is retried at most once a minute. If the new address stops answering for
   two minutes it tries the fallback, then its `.env`'s, and stays on whichever works; it tries
   the new one again every ten minutes (an address that answers the check but not a WebSocket
   would otherwise cut a working session each time). Builds download from the address the agent
   is connected through. Once the old names are retired it is told the new address alone, and
   never dials the old name or its `.env`'s again: a domain given up can be someone else's, and
   the node token goes with every dial. Nothing is sent to agents of an installation that never
   moved.
6. **Move back** is the same switch the other way while the old names are served; names made under
   the new apps domain since the move go back too, names that were there before stay. It names the
   dashboard it moves back to, so a request sent twice moves back once. **Retire** is refused
   while a server still connects through the old dashboard name (it would keep sending its token
   there); remove a server that is gone for good. **Retire** (the old dashboard name typed, the password and code) stops
   serving the old names; it cannot be undone.
7. **What cannot be changed from here is listed** after a move, with the exact values: servers not
   following yet (or not seen since), custom domains whose CNAME names an old address, services
   deployed while another apps domain was in use (they read `SERVERA_PUBLIC_DOMAIN`, a bucket's
   endpoint, TCP proxy names and other services' domains at deploy), identity
   providers, the GitHub App's addresses on GitHub, repository webhooks, the CLI and apps. Moving
   the dashboard while identity providers exist needs a confirmation that the new address was
   added at each: OpenID Connect and SAML use it from the switch on.

## Alternatives considered

- **Rewrite `.env` on every server** through a one-off container. Kept for later: the seed rule and
  the agents' own record make it unnecessary for correctness.
- **Hand the session over to the new name** with a one-time token. Kept for later: signing in once
  at the new name is safe and simple.
- **Prove through the person's browser** when the server cannot reach its own public address
  (hairpin NAT). Kept for later; such a move stays staged and can be cancelled.
- **Duplicate domain rows** for the old names: every reader of "the service's domain" would see two.

## Consequences

- An installation can leave a free name, or any name, without breaking an address on the way.
- The old names cost one more route each until retired.
- A server whose agent predates this keeps working through the old name and is listed, and holds
  Retire back; update it, or point its `SERVERA_SERVER_URL` at the new name.
- A server that followed the move and is offline when the old names are retired keeps the old name
  as its fallback until it reconnects through the new one; only if the new name fails for two
  minutes right after it comes back would it try the old one. Retire once the list is empty.
- TCP proxies keep their ports; clients that verify `tcp.<apps domain>` by name use the new one.
