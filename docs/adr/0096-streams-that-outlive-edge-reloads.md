# 0096. Streams that outlive edge reloads

- **Status:** Accepted
- **Date:** 2026-12-21

## Context

The edge loads its whole configuration again on every change of a route: a deploy, a domain added
or removed, a server that goes offline, a move of the installation's domains (ADR 0095). Caddy has
no partial update; even a change through its admin API to one route replaces the whole config.

On each reload the old `reverse_proxy` handlers are cleaned up, and they close the connections they
upgraded (HTTP/1.1 WebSockets) at once. So every deploy cut every WebSocket through the edge:
other servers' agents, the dashboard's live logs, and the apps' own connections. Requests that are
not upgraded (server-sent events, long polls, WebSockets over HTTP/2 or HTTP/3) are not cut: the
old server shuts down with an eternal grace period, so they run on. That means they also run on
after their host is removed or protected with sign-in.

Caddy's `stream_close_delay` keeps upgraded connections open for a while after a reload, but for
every route alike: a WebSocket to a host just removed, given to another service or put behind
sign-in would stay open as long as one to a host nothing happened to.

## Decision

1. **The edge image gets a module of Servera's own**, `streamguard` (in `images/edge/streamguard`),
   compiled in with the rate limit module (ADR 0063). It has two parts:
   - a handler, first on every route, that registers each request under the route's **access key**
     for as long as it runs: the host, the service and environment it reaches, and the sign-in check
     it passes (`AuthURL`). What is not access (upstreams, rate limits, sleep) is not in the key;
   - an app that, once a new configuration is running, ends every registered request whose key the
     new configuration no longer has, by cancelling its context. That closes an upgraded connection,
     a stream over HTTP/2 or HTTP/3, a server-sent event stream and a long poll alike.
2. **Upgraded connections outlive reloads**: `stream_close_delay` is 24 hours on the edge's proxies,
   only when the module is there. A stream whose key survives the reload goes on; one whose access
   changed ends with the reload that changed it.
3. **The registry belongs to the process**, not to a configuration: requests registered under one
   configuration are ended by the next one's app.
4. **An edge without the module** (an image from before this) refuses a configuration that names
   it. The agent then loads one without the guard and without the delay: what it did before.

## Failure modes

- **A reload that fails after the new app started**: Caddy stops the new apps and keeps the old
  configuration. The app ends streams two seconds after it starts, and only if it was not stopped
  meanwhile, so a refused configuration ends nothing.
- **A deploy**: the service keeps its key; its WebSockets stay open to the old container until it
  stops, which closes them, as the client would see at a restart.
- **A host removed, given to another service, or put behind sign-in, or its sign-in changed**: the
  key is gone; every request to it ends within about two seconds of the reload.
- **Many reloads in a row**: each app ends what its own configuration lacks; a stream registered
  under an older one is judged by the newest.
- **Memory**: an entry lives as long as its request; an old proxy handler, held by its open
  streams, is released when the last one ends or after 24 hours.
- **The edge restarting** (an upgrade of the edge image): every connection ends, as before.
- **A person signed out, or removed from a project, while connected**: sign-in is checked when a
  request starts, before this as after it; a WebSocket that was let in stays until it closes or its
  route's access changes.

## Alternatives considered

- **`stream_close_delay` alone**: keeps streams to a host that just lost its access.
- **Updating single routes through the admin API**: Caddy reloads the whole configuration anyway.
- **Routing in a module without reloads** (the table read at each request): the edge's features
  (certificates, sign-in, rate limits, sleep) would move into our own code; much more to own for
  the same effect.
- **A proxy in front of Caddy for WebSockets**: one more hop for every connection.

## Consequences

- Deploys, moves and route changes no longer cut WebSockets, so agents and live logs stay connected.
- Removing a host or putting it behind sign-in now also ends its server-sent events, long polls and
  HTTP/2 and HTTP/3 streams, which before ran on.
- The edge image has a module of our own to keep in step with Caddy's API; the edge version goes to
  `2.11.9-2`.
