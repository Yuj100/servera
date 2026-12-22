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

Most people who start at home have no domain. They have the free name their installation holds,
`k7f3q.servera.run`, and a name that is given to somebody has to open one day. The tunnel alone cannot
carry it: Cloudflare serves a name from the account that has its zone, and that one is ours. ADR 0097
found a way and left one thing to prove, that it works with an account that is not ours. It does: on
2026-12-22 two names under `servera.run` opened from another network through an empty, free account.

## Decision

1. **Publish is a switch, not an installation.** `POST /settings/publish` changes the door from `none` to
   `cloudflare` while everything runs, and `POST /settings/publish/stop` changes it back. The tunnel, its
   records and its connector are those of ADR 0086, kept by the same reconciler.
2. **At the free name, without a domain.** In the owner's account Servera makes, besides the tunnel, a
   Workers VPC service that is the edge behind it, a Worker that hands requests to that service, and a
   Pages project that has every address as a custom domain and hands its requests to the Worker. The names
   service answers the name and everything under it with a CNAME to the project. No address changes, so
   nothing is deployed again but what is told a bucket's address. The dialog offers this first.
3. **The names service learns `POST /v1/publish` and `/v1/unpublish`**, for a held name and its key. It
   takes a `*.pages.dev` name and nothing else. ADR 0097 wanted a challenge that shows the caller has the
   project; there is none, because Pages serves only the names that a project's owner added to it: a name
   pointed at somebody else's project leads to an error page. The name stays held: a renewal never gives it
   an address. Its records go after 30 days without a renewal and come back with the computer.
4. **Or under a domain of the owner's.** They choose one of the domains the token sees. The dashboard is `servera.<domain>`, the
   generated addresses keep their first part: `web-shop.k7f3q.servera.run` becomes
   `web-shop.example.com`. Only a domain itself is offered, not a name below it: Cloudflare's free
   certificate covers one level.
5. **One token for both**, made in Cloudflare's own form, which opens with everything chosen: Cloudflare
   Tunnel, Workers Scripts, Pages and Connectivity Directory for the free name, Zone Read and DNS Edit for
   a domain. A token without one of the two sets does for the other.
6. **Refused before, or done.** The token's permissions, the names, and records at Cloudflare that are
   somebody else's are checked first; then the door, the names and every address change in one
   transaction. A record that Servera did not make is never touched.
7. **The edge is found by its address, not its name.** Cloudflare remembers what a name behind a tunnel led
   to for ten minutes, and an edge that was updated can have another address on the network: everything
   would be away that long. The control plane looks every 15 seconds and tells the service when it changed,
   which takes effect in about five.
8. **A bucket opens before the apps are told.** Private, apps reach their buckets at the edge inside their
   own networks, over HTTP. That stays until the bucket's address is open at Cloudflare; then the edge gives
   the name up there and the services that refer to an endpoint are deployed again, with HTTPS. One that is
   being built just then follows once it runs.
9. **The names service is needed to open and to close, not to stay open.** What it was asked and what it
   answered is kept. While it is away, an installation that is published starts and goes on without it. Its
   refusal, of a suspended name for one, is shown.
10. **From the free name to a domain of one's own is stop, then publish.** Moving the dashboard
   (ADR 0095) is refused while published at the free name: two doors at once would need two sets of
   everything.
11. **The visitor's address is what the Worker says.** It overwrites `CF-Connecting-IP` and
   `X-Forwarded-For` with what Cloudflare told it, whatever the request claimed. The edge believes them from
   the connector's network only (ADR 0086), and only the Worker can reach the edge through the tunnel, so
   the secret between them that ADR 0097 planned is not needed.
12. **What was told the old addresses is told the new ones.** Once they are routed, running services with a
   generated address, or whose variables refer to one, are deployed again as they are.
13. **The way back is kept.** The private names stay held and stored with the door. Stopping puts them
    back, deploys the same services again, and removes what was made at Cloudflare; it is tried until it is
    done. The free name leads nowhere before its project goes, so that nobody can take the project's address
    while the name still points there.
14. **While it is private, its free name is not shown as an address.** It leads nowhere yet, and showing it
    was taken for a promise. The apps show the address that opens on the computer, and say which one opens
    when it is published.
15. **The computer's own addresses go on.** Published, everything still opens under `.localhost` there: the
    page **Publish** was pressed in stays, and the apps work without internet.

## Alternatives considered

- **A relay of ours:** no domain or account needed, and every visitor's traffic would pass through us.
  Ruled out by the project's owner, and by ADR 0097.
- **`cloudflared`'s quick tunnels** (`*.trycloudflare.com`): no account, but a new name at every start,
  for tests only by Cloudflare's own terms.
- **A Worker with the name as a custom domain:** only for zones of the same account.
- **A domain of the owner's only**, as this was first decided: simpler, one kind of record. But then the
  name every installation gets at home is good for nothing, and the first thing somebody without a domain
  hears is to buy one.
- **Several names in one wildcard domain:** Pages takes none. Every address is added by itself.

## Consequences

- A Cloudflare account is needed; a free one, without a domain or a card.
- A new address opens when Cloudflare has its certificate: one to three minutes in the trials.
- On the free plan, Cloudflare answers 100,000 requests a day at the free name, for all addresses together,
  and a project has 100 addresses. Past the day's requests Cloudflare says so until midnight UTC. A domain of
  one's own has neither limit.
- Cloudflare's Browser Integrity Check refuses a few clients at the free name, among them Python's `urllib`
  with its own user agent.
- Workers VPC is in beta, and Pages is being folded into Workers. All of it is in one file
  (`internal/server/freedoor.go`), so another way can take its place under the same names.
- Every published name costs two records in `servera.run`, as a server's does (ADR 0094).
- The limits of ADR 0086 hold: HTTP only, one server, 100 MB per upload on Cloudflare's free plan. Apps
  reach their buckets through Cloudflare too.
- The dashboard is on the internet afterwards. The dialog says it, and the list of what needs you asks an
  administrator without a second step to add one.
