# 0120. Build servers

- **Status:** Proposed
- **Date:** 2026-12-23
- **Refines:** [0006 Builds](0006-builds.md), [0011 Multi-node](0011-multi-node.md),
  [0031 Surviving the loss of a server](0031-surviving-a-node-loss.md)

## Context

A service is built on the server that runs it (ADR 0006). A build can need several times the processor
and memory its app needs, for a few minutes a day. On a small server it takes them from everything else
that runs there, or runs out of memory; the ways out are a server that is too big for the rest of the
day, or building elsewhere and giving Servera an image.

What a build elsewhere needs is here already: a server joins with one command (ADR 0011), and built
images are copied between servers over the private network, checked by their SHA-256 (ADR 0031).

## Decision

1. **An administrator marks a server for builds** (`nodes.builder`). It is an ordinary server in
   everything else: it is listed, watched and updated, from any provider or behind a router. It takes no
   new services, by the same switch that closes any server to them (`schedulable`), and what runs on it
   stays. Opening it to new services makes it an ordinary server again.
2. **A service asks for it**: `build.buildServer`, off by default, for a repository or an upload. Marking
   a server changes nothing for services that did not ask, since where a service is built also decides
   where its source and variables go.
3. **The agent did not change.** The build server gets the ordinary build request. Then the image is
   copied to the service's server as any image is. The copy on the build server stays, counts as the one
   that outlives a server, and is collected like any other.
4. **Two builds at once on each**, on the least busy with a free place; the others wait. They take none of
   the two places for builds on the servers that run the services.
5. **No quiet way back.** With no build server online, or none with the processor of the service's server,
   the deployment fails and says why. It is not built on the service's server, which the setting exists to
   protect.
6. **Not the home:** the server Servera itself runs on cannot be marked, and it
   does not move to one that is.

Which builds are where is kept in memory: a control plane that starts puts interrupted builds back in the
queue anyway.

## Alternatives considered

- **Every build goes to the build server once there is one.** One switch less, and it would move the
  source and variables of every project to a new machine because an administrator marked it.
- **A role instead of a mark on top of `schedulable`.** Everything that places work asks `schedulable`
  already, also in the apps on phones.
- **An image registry between the servers.** Another service to run, for what the image copy does.

## Consequences

- The build server gets what any server gets for a build: the source or the token to read it, and the
  service's variables.
- Every deployment copies the whole image over the private network.
- A build server that is off stops the deployments of the services that ask for one.
