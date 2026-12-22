# 0097. The public door: publishing from a computer at home

- **Status:** Accepted; the door `none` is built ([ADR 0099](0099-a-private-installation-on-your-mac.md)); the Cloudflare path is built ([ADR 0113](0113-publishing-a-private-installation.md), which changes how the names service and the edge trust it); the direct path is not
- **Date:** 2026-12-21
- **Refines:** [0085 Servers without a public address](0085-servers-without-a-public-address.md), [0086 An installation with no public server](0086-an-installation-with-no-public-server.md), [0094 A free name for every installation](0094-a-free-name-for-every-installation.md)

## Context

A person with only a computer at home should be able to give their projects live addresses with one
button, and later carry on with a rented server under the same addresses
([ADR 0098](0098-from-your-computer-to-a-server.md)). Two things stand in the way at home: the
router, which its owner can open, and a provider that gives many homes one IPv4 address, which
nobody at home can. On the line this was tested on (Starlink) a port maps to the same outside port
whatever it talks to, but strangers are not let in, and the router offers no port opening.

ADR 0086 solves it with a Cloudflare Tunnel, for people who already have a domain at Cloudflare. A
free name points at an address, so at home it leads to the router.

One rule was set by the project's owner: **no visitor's traffic passes through servers or accounts
of the Servera project.**

## Decision

1. **The door is a stored setting, on one server**, with the door before it: `none`, `address` (the
   server's or the home's own public address) or `cloudflare` (the owner's own account). It is no
   longer an installation mode chosen in `.env`. The connector, the names' certificate and the
   dashboard's routes belong to the door's server, so an old and a new door can be open at once.
2. **One button, Publish.** Servera tests the line and picks:
   - a line with its own address: the router is asked for ports 80 and 443 (PCP, NAT-PMP, UPnP), and
     the door counts as open only when a request from outside got the right answer. Nobody is in
     between;
   - any other line: **Connect Cloudflare**, one consent page (OAuth with PKCE) for the owner's own
     free account.
3. **The Cloudflare door needs no domain.** In the owner's account Servera keeps a tunnel, a Workers
   VPC service that points at the edge through it, a small Worker that forwards to that service, and
   a Pages project that carries each address under the free name as a custom domain. The names
   service answers those addresses with a CNAME to the project. A visitor goes to Cloudflare, in the
   owner's account, and through the tunnel to the computer. The edge believes the visitor's address
   and scheme only from the Worker, by a secret between them.
4. **The names service learns one more kind of record**, a Pages project under `pages.dev`, after a
   challenge that shows the caller controls it. It still never points a name at an address its
   caller does not have.
5. **What a person is told:** Cloudflare carries and can read the traffic in that door; a free
   account answers 100,000 requests a day; in the direct door the home's address is visible. The
   dashboard warns before a limit is reached.

## What was proven, and what was not

On 2026-12-21, from a Mac behind Starlink's shared address, with nothing opened and visitors on
another network, through `<name>.servera.run` and `<app>.<name>.servera.run`:

| Kind | Result |
|---|---|
| Pages and API calls | Work, about 0.2 s to the first byte |
| Redirects, several cookies in one answer | Unchanged |
| Server-sent events | Arrive one by one, about 50 ms after they were sent |
| WebSockets | Work, 60 ms a round trip |
| 30 MB upload | Intact, 9 s |
| 20 MB download | 9 s: the line's upload speed |
| Webhooks with Stripe's and GitHub's user agents | Work |
| Python's `urllib` | 403 from Cloudflare's Browser Integrity Check, which Pages does not turn off |
| A new address's certificate | Under two minutes, from Google Trust Services, so not out of `servera.run`'s Let's Encrypt limit |

On 2026-12-22 the same worked with everything in a new, free account that does not hold `servera.run`:
a 30 MB upload in 5 s, a new address after 65 and 151 seconds. Still to prove: the consent with a public
OAuth client (until then the owner makes a token in Cloudflare's own form).

Workers VPC is in beta and free while it is, and Cloudflare is folding Pages into Workers, so both
sit behind one interface in the code. Cloudflare's terms do not forbid this use in so many words;
a written answer is asked for before release.

## Alternatives considered

- **A relay run by the project**, passing TLS through unread: simple and works everywhere, but the
  project would carry everyone's traffic. Ruled out by its owner.
- **Quick tunnels** (`trycloudflare.com`): no account, but for testing only by Cloudflare's own
  words, without server-sent events, and the address changes at each start.
- **Tailscale Funnel:** names under `ts.net` only, with an unstated bandwidth limit.
- **Peer to peer to the visitor's browser** (WebRTC under a service worker): works for people in a
  browser on many lines, never for webhooks, API clients and search engines, which is what a "live
  API address" is for.
- **IPv6 only:** about a fifth of visitors in Türkiye have it (Google, December 2026), and this
  line's router lets none in.
