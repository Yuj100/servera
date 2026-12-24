# 0120. Build servers

- **Status:** Accepted
- **Date:** 2026-12-24
- **Refines:** [0006 Builds](0006-builds.md), [0011 Multi-node](0011-multi-node.md),
  [0031 Surviving the loss of a server](0031-surviving-a-node-loss.md)

## Context

A service is built on the server that runs it (ADR 0006). A build can need several times the processor
and memory its app needs, for a few minutes a day. On a small server it takes them from everything else
that runs there, or runs out of memory; the ways out are a server that is too big for the rest of the
day, or building elsewhere and giving Servera an image.

What a build elsewhere needs is mostly here: a server joins with one command (ADR 0011), and built images
are copied between servers over the private network, checked by their SHA-256 (ADR 0031).

## Decision

1. **An administrator makes a server a build server** (`nodes.build_server`). It is an ordinary server in
   everything else: it is listed, watched and updated, from any provider or behind a router. It takes no
   new services, by the same switch that closes any server to them (`schedulable`), and what runs on it
   stays. Opening it to new services makes it an ordinary server again.
2. **A service asks for it**: `build.buildServer`, off by default, for a repository or an upload. A build
   server changes nothing for services that did not ask, since where a service is built also decides
   where its source and variables go. The setting means nothing for a function or an image.
3. **It gets the ordinary build request; then the image is copied** to the service's server as any image
   is. The name is the one that was asked for: what the build server answers is not read, and an agent
   loads an archive only when every image in it has that name (the feature `image-names`, which the
   service's server must have). A build server that was taken over can spoil what it builds, and nothing
   else.
4. **It gets no more than the build needs.** GitHub's token for fetching code is one that only reads
   (`contents: read`), apart from the one Servera reports with. An upload is served to the server that
   builds it while it builds it, and then not to the service's own.
5. **Two builds at once on each**, on the least busy with a free place. The others wait, the oldest
   deployment first, before their variables and token are read and before the hour a build may take
   begins. They take none of the places for builds on the servers that run the services. A build that
   waits breaks nothing when Servera restarts, so an update or a move of the home does not wait for it.
6. **No quiet way back.** A build server that is away is waited for as long as a service's own server is
   (five minutes; without an end for what a lost server ran). With none, or none that has the processor of
   the service's server or reaches it, the deployment fails and says which. It is not built on the
   service's server, which the setting exists to protect.
7. **Not the home, not a voter, and only one that fits:** the server Servera itself runs on cannot be a
   build server, nor one that only votes (ADR 0033), nor one whose processor no other server has. The
   home does not move to one.
8. **Its image is no spare while another server can keep one.** The copy that outlives a server (ADR 0031)
   goes to a server that takes work, which starts it at once; only where there is none does the build
   server's own count. Its images are collected like any other.

Which builds are where is kept in memory: a control plane that starts puts interrupted builds back in the
queue anyway. A deployment built a second time forgets where its first image was, since both have one
name.

## Alternatives considered

- **Every build goes to the build server once there is one**, by itself or with a switch on its page. One
  press fewer for each service, and it would send the source and variables of every project to a new
  machine at once, and stop every deployment while that machine is off.
- **A role instead of a mark on top of `schedulable`.** Everything that places work asks `schedulable`
  already, also in the apps on phones.
- **An image registry between the servers.** Another service to run, for what the image copy does.
- **Wait in the queue instead of in the deployment's own run.** A move whose image is gone finds out only
  there that it has to build, so the wait is needed there anyway.

## Consequences

- The build server gets what any server gets for a build: the source or a token to read it, and the
  service's variables. The access token of a GitLab, Gitea or Forgejo connection and the one in
  `SERVERA_GITHUB_TOKEN` last until they are replaced, and can do what they were made for.
- Every deployment copies the whole image over the private network.
- A build server that is off stops the deployments of the services that ask for one.
- Servers with an older agent have to be updated before their services can be built elsewhere.
- The setting is one more field of a service's configuration. A client that saves the whole of it has to
  keep fields it does not know, as the apps do.
