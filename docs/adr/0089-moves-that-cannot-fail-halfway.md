# 0089. Moves that cannot fail halfway

- **Status:** Accepted
- **Date:** 2026-12-21
- **Refines:** [0031 Surviving a node loss](0031-surviving-a-node-loss.md), [0088 A Mac as a server, in one click](0088-a-mac-as-a-server-in-one-click.md)

## Context

The first database moved to a Mac (ADR 0088) went down and stayed down. It was a Postgres created
while the installation was built from source, so it ran `servera/postgres:18-<commit>`: an image
built on the control plane, which only that server had and nothing can pull. The move took its
backup, stopped it, copied its volume to the Mac, and only then asked the Mac to start it, which the
Mac could not: the image was not there, and could not have run there anyway, being `amd64` on an
`arm64` server. Nothing brought it back: the rollback covered a failed copy only, and moving it back
by hand was refused, because a move first backs the database up and the database was not running.
It was brought back by pointing its volume at the copy its old server still held.

Three things made that possible, each wider than this one database:

- A move asked the target nothing before stopping the service.
- A move whose service failed to start on the target after the copy stayed failed.
- Servers of different processors share an installation now (a Mac beside a VPS), but built images
  were copied between servers without regard to the processor they were built for.

## Decision

### 1. The target is asked first

Before a move stops anything, the target is asked to get the image the service runs (pulled by its
digest, or found on the server) and to say whether it can run it. The agent now reports the
processor an image was built for and refuses one built for another, with the reason; the control
plane compares it too, for agents older than this release. If the target cannot, the move is
refused with that reason and nothing changes. An image Servera built from the service's code needs
no check: it is copied to the target, or built again there (3).

### 2. An old image of Servera's own becomes this release's

A database on an image of Servera's own that the target cannot get, when this release has a build of
the same PostgreSQL major the target can run, moves onto that build: the move sets it in the
database's settings, exactly as Settings → Database → Update does (the same major, the same data
directory; the update the dashboard already offers such a database), and the move's deployment runs
it. The audit log records the update, with the move as its reason. Without such a build, the move is
refused and says to update the database first.

### 3. Built images stay on their processor

A built image is copied only between servers of the same processor (`capacity.arch`, which every
agent reports). A move or a replica on a server of another processor builds the same commit or
upload again there, as it already did when no server could give the image; the spare copy kept for
a node loss goes to a server of the same processor.

### 4. A move that does not start goes back by itself

After the copy, the control plane follows the move's deployment. If it fails before the service ran
on the target, the volume and the service are pointed back at the server they came from, whose copy
is current (nothing has run on the target since), and the service is deployed there again; its log
says why. The copy left on the target is then the one the volume cleaner removes a day later. Moving
back by hand under the same condition takes no backup and no copy, so a database that is not running
can be moved back.

"Current" is checked in the database: the volume's old server still holds its copy
(`moved_from_node`, cleared once the cleaner removed it) and no deployment of the service went live
on its new server since `moved_at`.

## Failure modes

| What happens | Effect | Why it is acceptable |
| --- | --- | --- |
| The target is slow to pull a large image | The move request waits (up to 20 minutes) before anything stops | The pull would happen anyway, after the database stopped; now it happens before |
| The control plane restarts while it follows a move | The move is not undone by itself | Moving back by hand works under the same condition (4) |
| The service ran on the target, then failed | Nothing goes back by itself | The old copy is older than the data; a restore or a move with a copy is the way |
| The volume cleaner removed the old copy | Nothing goes back without a copy | A day after the move, as before |

## Verified

On the local stack (three servers): a database on an old image the target lacked moved onto this
release's build, with its data; with no build the target could run, the move was refused and the
database kept serving; with the image taken away from the target after the check, the start failed
and the database was back on its old server with its data, by itself. Store tests cover when a move
back needs no copy.

## Consequences

- A move can no longer leave a database stopped on a server that cannot run it.
- A database on an image only one server has moves only onto this release's image, which is also
  what keeps it up to date.
