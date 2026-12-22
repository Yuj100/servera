# 0113. Publishing a private installation

- **Status:** Accepted
- **Date:** 2026-12-22
- **Refines:** [0086 An installation with no public server](0086-an-installation-with-no-public-server.md),
  [0098 From your computer to a server](0098-from-your-computer-to-a-server.md),
  [0099 A private installation on your Mac](0099-a-private-installation-on-your-mac.md)

## Context

A computer at home runs Servera for itself (ADR 0099). To let others in, nothing of ours may stand in
between: every visitor comes through the owner's own line and accounts. Many lines let nobody in at
all (carrier-grade NAT, Starlink), so an address that points at the computer is no answer for them. A
Cloudflare Tunnel is one (ADR 0086): the computer opens it outwards, in the owner's account. Until now
it could only be chosen when Servera was installed.

The free name such an installation holds, `k7f3q.servera.run`, cannot go through that tunnel: Cloudflare
serves a name from the account that has its zone, and that one is ours.

## Decision

1. **Publish is a switch, not an installation.** `POST /settings/publish` changes the door from `none` to
   `cloudflare` while everything runs, and `POST /settings/publish/stop` changes it back. The tunnel, its
   records and its connector are those of ADR 0086, kept by the same reconciler.
2. **Under a domain of the owner's.** They connect Cloudflare with a token (Zone Read, DNS Edit,
   Cloudflare Tunnel Edit) and choose one of its domains. The dashboard is `servera.<domain>`, the
   generated addresses keep their first part: `web-shop.k7f3q.servera.run` becomes
   `web-shop.example.com`. Only a domain itself is offered, not a name below it: Cloudflare's free
   certificate covers one level.
3. **Refused before, or done.** The token's permissions, the names, and records at Cloudflare that are
   somebody else's are checked first; then the door, the names and every address change in one
   transaction. A record that Servera did not make is never touched.
4. **What was told the old addresses is told the new ones.** Once they are routed, running services with a
   generated address, or whose variables refer to one, are deployed again as they are.
5. **The way back is kept.** The private names stay held and stored with the door. Stopping puts them
   back, deploys the same services again, and removes the records and the tunnel at Cloudflare; it is
   tried until it is done.
6. **While it is private, its free name is not shown as an address.** It leads nowhere, and showing it was
   taken for a promise. The apps show the address that opens on the computer.

## Alternatives considered

- **A relay of ours:** no domain or account needed, and every visitor's traffic would pass through us.
  Ruled out by the project's owner, and by ADR 0097.
- **`cloudflared`'s quick tunnels** (`*.trycloudflare.com`): no account, but a new name at every start,
  for tests only by Cloudflare's own terms.
- **The free name through the owner's account:** Cloudflare may allow it with a Pages project or a Worker
  that has the name as a custom domain. Not proven across accounts; it stays open.

## Consequences

- A domain at Cloudflare is needed. Without one there is nothing to publish under, and the dialog says so.
- The limits of ADR 0086 hold: HTTP only, one server, 100 MB per upload on Cloudflare's free plan. Apps
  reach their buckets through Cloudflare too.
- The dashboard is on the internet afterwards. The dialog says it, and the list of what needs you asks an
  administrator without a second step to add one.
