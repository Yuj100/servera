# 0125. Switching from Dokploy: the cutover there is, with one command

- **Status:** Proposed
- **Date:** 2026-12-24

## Context

A move from Railway ends with a switch: pause the apps there, copy the data once more, point the domains
here, and Move Back ([ADR 0025](0025-moving-from-railway.md)). A project from Dokploy comes over
([ADR 0121](0121-moving-from-dokploy.md)) and so does its data ([ADR 0123](0123-copying-data-from-dokploy.md)),
but its domains are pointed here by hand, and what its apps write meanwhile is lost unless somebody
remembers to stop them first. Servera cannot read Dokploy's databases by itself: a person runs a command
there. Its key is not kept.

## Decision

1. **The same cutover, with the same steps.** DNS, certificates, Cloudflare's proxy, Move Back and "all or
   nothing" are the code that Railway's switch runs. Only pausing, copying and starting again differ.
2. **One command does it all.** The switch copies the data itself, so copying before it is a choice, for
   whoever wants to try the project with its data first. Where all of it was copied already, the last copy can
   be turned off, and there is no command at all; the dialog says what that leaves behind.
3. **Nothing stops before the command runs.** The switch waits for it, up to an hour. Once its script runs as
   root and has the tools it needs, it asks whether it may read. Servera then stops the apps, and only then says
   yes. A command nobody runs, or whose `sudo` still asks for a password, costs no downtime.
4. **Applications are stopped through Dokploy's API** (`application.stop`), so that Dokploy shows them as
   stopped. The script sees to it that they did, and gives up after two minutes. What was already stopped there is
   neither stopped nor started, and the script refuses if it runs all the same.
5. **The apps of a Compose stack are stopped by the script**, one by one. Dokploy stops only a whole stack,
   with the database that is still to be read. Without a copy the whole stack is stopped.
6. **The key is typed again for the switch, and for Move Back.** It stays in memory while they run. It is tried
   with a read before anything starts. It needs the right to deploy.
7. **Whatever ends the switch early starts the apps again:** a copy that fails, a certificate that does not
   come, Cancel, and the end of the script, which says so to Servera also after Ctrl-C. A Dokploy that does not
   answer is asked for ten minutes. While the script lives it is heard from every 20 seconds; after five
   minutes without a word the switch fails. Where Servera does not know the switch any more, as after a crash,
   the script starts the apps as they were by itself.
8. **A command from before the switch stops working when the switch starts**, and none is made after it: it
   would write over what was written here since. The switch's own can be made anew until it runs, by whoever
   may switch.
9. **Everything starts as it was.** Dokploy's `application.start` gives an application one replica, and its
   `compose.start` does nothing for a Swarm stack (read in its source, v0.25 to v0.31). So an application with more
   replicas or Swarm settings is started with `application.reload`, and a Swarm stack with `compose.redeploy`,
   whose end Servera waits for.
10. **What was not imported is named**, before the command runs and at the end: it goes on running there, and may
    write to a database that has moved.

## Alternatives considered

- **Always a copy before and one with the switch**, as for Railway: there it costs a click, here a second
  command on another server.
- **A command that stays there and waits for the switch:** one command as well, but a root process on a
  production server for days.
- **Stopping and starting by command alone, without the key:** Move Back, and starting again after a lost
  connection, would need a person on that server while the site is down.
- **Keeping the key until the move is finished:** one question less, for a key that opens all of Dokploy.

## Consequences

- The site is down from the moment the command runs until the domains point here: as long as the copy takes, and
  about a minute more.
- Move Back does not bring back what was written here.
- After a restart of Servera a switch is over. The script starts the apps if it still runs; otherwise they stay
  stopped on Dokploy until Move Back, with the key.
- A switch may copy for 12 hours. DNS and the certificates have half an hour of their own after that.
- `application.reload` and `compose.redeploy` also apply settings that were saved there and never deployed.
- `compose.start` and `compose.redeploy` start a whole stack, also a service of it that somebody had stopped by hand.
- A push to a repository that Dokploy deploys by itself starts an app there again.
- The command stops and copies only what the server it runs on can reach. It refuses, before anything stops, if a
  Compose stack has nothing there: its apps would go on writing on another server.
- A service of an imported stack that was itself left out of the import is not named, and goes on running during
  a switch with a copy.
- `internal/server/moveswitch_docker_test.go` runs the command against a Swarm with an application, a Compose
  stack and a Swarm stack where `SERVERA_TEST_SWITCH_DOCKER` is set.
