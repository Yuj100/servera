# 0098. From your own computer to a server

- **Status:** Accepted; the moves of single services and the installation on a Mac ([ADR 0099](0099-a-private-installation-on-your-mac.md)) are built; points 1 to 3 are superseded by [ADR 0115](0115-moving-the-home.md)
- **Date:** 2026-12-21
- **Refines:** [0088 A Mac as a server, in one click](0088-a-mac-as-a-server-in-one-click.md), [0089 Moves that cannot fail halfway](0089-moves-that-cannot-fail-halfway.md), [0090 A move shows its steps](0090-a-move-shows-its-steps.md), [0095 Moving the installation's domains](0095-moving-the-installations-domains.md)

## Context

Someone starts without a server: Servera on their computer, their projects public through a door of
their own ([ADR 0097](0097-the-public-door.md)). Later they rent a server, connect it, move the
projects there, and may switch the computer off. Every address stays the same throughout, and
nothing is lost whenever a step is interrupted.

Today a computer can only join an installation that already runs elsewhere, and the control plane
stays on the server it was installed on.

## Decision

1. **An installation has one home, and only the home acts.** Connecting the first real server makes
   it the home at once: the dashboard, its database, secrets, uploads and buckets move there first,
   and the computer becomes an ordinary server behind a router (ADR 0085). Projects moved after that
   are really served from the real server, and a computer that sleeps stops only what still runs on
   it.
2. **The home is moved by a program on the old home**, over SSH, never by joining the server as a
   worker first. It prepares the new home completely while the old one runs (same version, its
   certificate, a trial restore, a check that the ports answer), then stops the old one, copies the
   rest, compares every table's rows and every object, and only then starts the new one. The old
   home is retired before the new one starts: a short pause is accepted, two homes are not. Before
   that point any failure or reboot resumes the old home by itself.
3. **Addresses change last.** The old door keeps serving until the new one answered from outside for
   the dashboard and for an app that still runs on the computer.
4. **Copying never deletes the source.** The old database volume and each moved service's data stay
   until a person removes them.
5. **Switching the computer off is offered only when nothing needs it:** no service, volume or only
   copy of a backup, its door closed and quiet, and a backup made on the new home.

## Moving a service with its data (built)

Trying this journey with an app dropped as a folder, on a computer behind a router with a slow
line, found faults in the moves every installation has. Now:

- The service starts on its new server from **what it ran**: the same image, copied ahead while it
  still runs, with pending changes still pending. Before, an app uploaded as a folder stopped, had
  its data copied, and failed for want of a source; a Postgres lost the start options its extensions
  need.
- **A copy outlives the agents' connections.** Its bytes go over the mesh, so a home line whose
  connection to the control plane drops and returns no longer ends it.
- **A finished job's result is told again on the next connection** (kept for ten minutes): a write
  into a line that is already cut succeeds and reaches nobody, and a move then waited hours with the
  service stopped. The same held for builds and backups. When the agent itself restarted, its jobs
  fail at once instead.
- What an interrupted move left on the target is replaced by the next try. Any other data found
  there is still refused, not deleted.
- A target without room for the data, or a service without anything to start from, is refused before
  the service stops. So is moving a bucket, whose files never moved.

Checked with a client that writes and counts only confirmed writes, 210 MB over 60 Mbit/s: none lost
moving there and back, with the line cut for 25 seconds in the middle, and with the agent restarted
in the middle and the move tried again. Unavailable for 4 seconds with little data, and for the time
of the copy otherwise.

Between processors (an Apple computer to an x86 server) the image is still built on the target after
the data moved; building it ahead is next.

## Order of work

1. Servera on this Mac: a whole installation from the app, private at first.
2. Publish through the owner's Cloudflare account (ADR 0097).
3. The same button on a line with its own address.
4. Connect a real server; it becomes the home.
5. Move everything to it, estimated first, continuing after interruptions.
6. Switch the computer off.

## Alternatives considered

- **Moving the control plane last:** until then every visitor still enters through the computer, so
  the projects would not be served by the real server at all.
- **Keeping the control plane at home for good:** the installation would need the computer forever.
- **Copying the live control plane by database replication:** more moving parts for a pause of
  minutes once in an installation's life.
