# 0090. A move shows its steps

- **Status:** Accepted
- **Date:** 2026-12-21
- **Refines:** [0089 Moves that cannot fail halfway](0089-moves-that-cannot-fail-halfway.md)

## Context

Moving a service with a volume (a database, Redis) did its work inside the request: the check that
the target can run it (ADR 0089, which can pull an image of a gigabyte the first time), a backup, the
stop, and the copy of the data. The dashboard and the apps showed a spinner on the Move button for
all of it, minutes for a large database, and nothing else: not what was happening, not how far the
copy got. A move of a service without a volume answered at once, so the difference looked like a
hang.

## Decision

### 1. The move is a deployment from its first step

The request checks what it can at once (takeover, volumes, the servers online) and creates the
move's deployment on the target, in a new status, `moving`, then answers with it. The work goes on in
the background, and the deployment's detail says each step:

1. "Checking that <target> can run it"
2. "Backing up" (a database)
3. "Stopping on <server>"
4. "Copying the data to <target>: 72.1 MB of 118.0 MB"

Once the data is on the target, the deployment is queued and starts there as any deployment does
(building, deploying, live), with the settings it took on the way (ADR 0089). A step that fails
before the data moved leaves the service where it was; once it stopped, the service runs on its
server again, as before.

`moving` is its own status, not `waiting` or `queued`: the CI waiter releases waiting deployments,
the deployer claims queued ones, and both would take a move before its data arrived. It is "in use"
(its server cannot be removed during it) and shown as deploying; the database's check constraint
allows it (migration 00066). While a service moves, a new deployment of it is refused, whichever
way it is asked for (a commit, a redeploy, a rollback, a push, an upload): it would start on the old
server without its data. For the same reason a move is refused while a deployment is under way. A
push is deployed once the move is done.

### 2. The copy reports how far it got

The sender prints the bytes sent every two seconds; the agent passes those lines on as the
request's log while it runs, and the control plane writes them into the step at most once a second.
Agents before this release send none: the step then says only that it copies.

### 3. Every client shows the deployment

The dashboard's card, the service's Server setting and its deployments, and the Mac and iPhone
apps all show a deployment's status and detail already; they now name `moving` ("Moving", its
steps "Moving the data → Building → Deploying") and draw the copy as a bar, read from the step's
amounts. The Move dialog closes at once. Apps older than this release show the status as unknown
for the minutes of a move.

### 4. A restart in the middle

At start, a move left `moving` goes on on the target when its data got there (the volume points at
it), and otherwise fails and the service runs on its server again. What starts it there waits for that
server as long as it is away.

## Consequences

- A move answers in a moment and shows where it is, in the dashboard and the apps.
- A deployment's status has one more value for API clients to read.
