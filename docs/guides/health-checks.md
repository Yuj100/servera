# Health checks

A service's health check decides when a new deployment takes traffic, and, with **Keep
checking** on, keeps watching it afterwards ([ADR 0052](../adr/0052-liveness-checks.md)). Set it
in the service's **Settings → Running → Health check**.

## When a deployment is healthy

- **HTTP path:** the path (for example `/health`) answers with a 2xx or a redirect.
- **Command:** a one-line command run in the container exits 0, for example
  `pg_isready -q` or `curl -fsS localhost:3000/health`. It runs with `sh -c`, so the image needs a
  shell; it has 10 seconds.
- **Neither:** a service with a domain is healthy once its port accepts connections; one without
  traffic (a worker) once it has kept running for a few seconds.

While it waits, the deployment says what the last try met: nothing listens on the port, the path
answered 404, the command ended with 1. When it fails, that is the reason it gives.

The old deployment keeps serving until the new one is healthy. One that is not healthy within
**Give up after** (300 seconds by default, with or without a path or a command) fails, and the old
one stays.

## Keep checking

Once a deployment is live, nothing else notices a process that hangs or deadlocks while it keeps
running. With **Keep checking** on (it needs a path or a command), every replica is checked every
20 seconds. After 3 failures in a row:

| Restart policy | What happens |
|---|---|
| On failure, Always | The replica is restarted, up to the policy's maximum (10 by default); a replica that passes for 30 minutes is forgiven its earlier restarts. |
| Never | The replica is marked **unresponsive**: the deployment shows as crashed and the **Crashed** alert goes out. It is healthy again, with a **Recovered** alert, once it answers. |

A replica that is restarted counts in its restarts, and its deployment says why. Restarts that run
out leave it unresponsive, as with Never. Like the other deploy settings, a change to the health
check takes effect with the next deployment.

The policy is about an app that stops by itself. When its server restarts, what ran there runs again,
with On failure also when the app closed cleanly; with Never it stays stopped.

Databases are not checked this way: a database with a standby is watched by automatic takeover
([high availability](high-availability.md)).

In `servera.ts`: `deploy: { healthcheckPath: "/health", liveness: true }` or
`deploy: { healthcheckCommand: "pg_isready -q", liveness: true }`.

## Switching to the new deployment

Once the new deployment is healthy, Servera opens the pages people open on both versions, and does not
switch when one is broken ([the first visitor](first-visitor.md)). Then it takes the traffic, and the
previous one stops in two steps, each set under Settings → Running → Advanced
([ADR 0060](../adr/0060-overlap-and-draining.md)):

- **Overlap**: how long the previous deployment keeps running after the switch, for the requests it
  is still answering (a slow upload, a long report). Left empty, it is the draining time.
- **Draining**: once it is stopped, how long each replica has between SIGTERM and SIGKILL to finish
  its work: 10 seconds by default, never less.

An app that stops at once on SIGTERM loses nothing during the overlap; one that finishes its work
when asked to stop needs a draining time long enough for it. In `railway.json` and `servera.ts` they
are `overlapSeconds` and `drainingSeconds` (`drainSeconds` in `servera.ts`).
