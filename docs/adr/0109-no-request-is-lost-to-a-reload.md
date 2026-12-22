# 0109. No request is lost to a reload of the edge

- **Status:** Accepted
- **Date:** 2026-12-22

## Context

The edge loads its whole configuration again on every change of a route, so with every deploy. Caddy
starts the new HTTP server beside the old one and shuts the old one down, which is meant to lose nothing.
Measured on a server with 16 visitors at a time, each on a new connection, it lost about five requests
with every reload (257 of 49,924 in 54 reloads). A browser repeats a request that fails on a connection it
kept, but not one that fails on a new connection: that visitor sees an error page.

There were two causes, and each loses requests without the other:

- Go's HTTP server drops a request it has just read when it is shutting down (`conn.serve`). A visitor who
  connected a moment before the reload gets an empty answer.
- Both servers listen on the port with `SO_REUSEPORT`. The kernel gives each new connection to one of
  the two listeners. What waits at the old one when it closes is reset.

## Decision

1. **The edge's Go answers a request it has read, then closes the connection.** The image (ADR 0063)
   changes one condition in the compiler's `net/http` before Caddy is built. The build fails when that
   line is not found exactly once, so a new Go version is looked at, not guessed.
2. **The kernel hands waiting connections on** (`net.ipv4.tcp_migrate_req`, from Linux 5.14). The setting
   belongs to the network of the edge's container. The agent sets it after each start of the edge, from a
   container of a moment that shares only that network and has only the right to change it.
3. `scripts/edge-image-test.sh` loads 40 configurations under visitors and accepts no lost request.

With both, the same measurement lost none of 40,949 requests in 54 reloads.

## Considered

- **`sysctls` in the compose file.** Docker refuses to start the container on a kernel that does not know
  the setting: an older server would lose its edge to an upgrade.
- **Fewer reloads.** Caddy has no partial update, and one reload with each deploy remains.
- **A listener of our own that waits for the first bytes.** It makes the window smaller, does not close
  it, and stands in the way of TLS and HTTP/2.

## Consequences

- The edge image is `2.11.9-4`: an upgrade restarts the edge once on each server.
- On kernels before 5.14 the first cause is gone and the second stays.
- A connection a browser kept open and uses at the very moment it is closed still fails, as with any
  HTTP server; browsers repeat that request by themselves.
