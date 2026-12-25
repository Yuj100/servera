# 0133. An extension can add build servers

- **Status:** Accepted
- **Date:** 2026-12-25
- **Related:** [0129 Extensions](0129-extensions.md) (its point 15), [0120 Build servers](0120-build-servers.md)

## Context

A build server that waits for work all day costs as much as one that builds all day. Providers charge by the
hour, so a server could be there only while something builds. Which provider, which size and when to let it go
differ from person to person and change without Servera, so this belongs into an extension. What it needs from
Servera is the same for all of them: to know that a build waits, and to add a server that builds it.

## Decision

1. **One permission, `build-servers`, for both.** An extension that has it sees the builds of its projects that
   wait for a build server, and adds, retires and removes build servers. It says when and where; Servera never
   learns of the provider, and has no key of it.
2. **The extension names a server, and `PUT` adds it once.** Its answer has the command with which the server joins.
   Asked again before it has joined, it is the same server with a new command, and the one before opens nothing any
   more. So an answer that was lost costs nothing.
3. **Such a server builds, and only for the projects a person chose.** It is on the private network, takes no
   services, and is in no list of servers: nobody has to look after it, and it is gone before they could.
4. **It is let go in three steps: retire, delete at the provider, remove.** A retired one gets no build any more, and one
   that builds cannot be retired. Otherwise a build could begin between looking and deleting. Servera forgets it
   last, so an extension that stopped on the way finds it again.
5. **How many there can be is a person's choice**, beside the projects: at a time, and new ones an hour, 2 and 2 to begin
   with and at most 20. Servera keeps to it. A mistake in an extension costs money, and this is its limit.
6. **A build waits for an answer, not forever.** Five minutes for a server to be added, ten for it to join. An
   extension that adds none says why, and when every one that could has said so the deployment fails with those words
   at once. A server's own rules stay: nothing is built elsewhere instead.
7. **Removing the extension waits for its servers.** **Remove Anyway** lists those that are left and disconnects
   them; they stay at the provider, and that is what the list is for. An update to a version without the permission is
   refused while there are any.
8. **It reaches less than any other server.** Servers reach only Servera's own ports of each other
   ([ADR 0011](0011-multi-node.md)), and this waited for that. One that an extension ordered reaches fewer still: the
   home's door, and the ports at which a server takes an image. It reaches no container, also none with a domain, and no
   other server like it. Each server keeps to this itself, by a list of their addresses that it gets with the mesh, so one
   that is not updated yet is closed to them only as far as to any other.
9. **Not on an installation without a public address.** A server that nobody sits at has to reach Servera from the
   internet, by an address that is known before it exists. The install page says so.
10. **Settings can be in groups.** One extension can rent at several providers, and nobody has an account at each. Keys
    stay settings, since a page never asks for a secret ([ADR 0129](0129-extensions.md)), so the file says which belong
    together. A person adds a group, and all of it is filled in, or nothing.

## Alternatives considered

- **Hetzner in Servera itself.** Written first. Each provider would be code, prices and mistakes of Servera's own.
- **An extension marks any server as a build server.** It would have to see and change the servers people added.
- **Servera decides when one is needed and calls the extension.** It would need to know what an hour costs and how
  long a server takes to start.
- **A permission for all servers, not only for building.** A server that runs services holds data and cannot
  disappear. That is another question.

## Consequences

- Whoever runs such a server can read the source and the variables of what it builds. The install page says that,
  in Servera's words.
- What waits, what was refused and what is building is in memory, as for every build server. After a restart the
  extension is told to look at everything again.
- The first extension that uses it rents servers at Hetzner and Amazon Lightsail. It has its own repository, and is
  reviewed and listed like any other.
