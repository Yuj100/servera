# 0125. Switching from Dokploy: the cutover there is, with one command

- **Status:** Accepted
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
   What cannot work is refused while the site is up: a database that is too new for the one here
   ([ADR 0123](0123-copying-data-from-dokploy.md)) or does not run there, a volume whose folder is not there, an
   app on another server, and an app with the Swarm mode Global, of which Dokploy says that it stopped and leaves
   it running. Docker does not change the mode of a service, so such an app needs its service removed by hand
   before it is deployed as Replicated. Also refused is an app that point 10 would start from its saved settings
   and whose last deployment failed: starting it again would repeat that.
4. **Applications are stopped through Dokploy's API** (`application.stop`), so that Dokploy shows them as
   stopped: the first by itself, as a key that may not has stopped nothing then, and the others four at a time.
   The script sees to it that they did, and gives up after two minutes. What was already stopped there is
   neither stopped nor started, and the script refuses if it runs all the same.
5. **The apps of a Compose stack are stopped by the script**, four at a time. Dokploy stops only a whole stack,
   with the database that is still to be read. Without a copy the whole stack is stopped, and DNS waits 15
   seconds after that: Docker ends an app that does not listen after ten. As Dokploy says that it stopped an app
   also where Docker refused, Servera then asks it for the containers, and gives up if one still runs after two
   minutes. Dokploy shows only those of one server of a Swarm, and where it does not answer that, the wait is all.
6. **The key is typed again for the switch, and for Move Back.** It stays in memory while they run. It is tried
   with a read before anything starts. It needs the right to deploy, which only stopping an app shows. One that
   is refused there has stopped nothing. A key may also see only some of a project's apps: Move Back reads each
   one that it will start before it starts any.
7. **Whatever ends the switch early starts the apps again:** a copy that fails, a certificate that does not
   come, Cancel, and the end of the script, which says so to Servera also after Ctrl-C. Servera starts each app by
   itself, so that a stack that Dokploy has queued holds up no other, and asks a Dokploy that does not answer for
   ten minutes. An error of Dokploy's own, which is JSON with a message and a code, is an answer: it is shown, and
   asked for three times only. A 401 without a reason counts as no answer: Dokploy knows no key while its own
   database is away. An app that never had a service in Docker is nothing to start. One database or
   volume that fails ends the switch at once, where a copy by itself goes on with the others. Servera needs its own database for none of that: what it stopped is in memory too, and an app that
   could not be written down is not stopped.
8. **The script stays until the switch is over, as it can always start the apps.** It wrote down how each ran
   before anything stopped. It asks every five seconds whether the switch goes on, and is told so for as long as the
   data goes in and the domains are pointed. Once it is not, the script breaks off what it reads and asks what
   became of the apps: Servera starts them (it asks again, for a minute), the replicas are left to the script
   (point 10), nothing is left to do, or Servera could not. In the last case, after that minute, and where Servera
   does not know the switch any more, as after a crash, it starts them as they were. Once the last of the data may
   have arrived, a switch that Servera does not know may have gone on. The script then asks with a token that
   outlives a restart, and Servera answers from its record: unless all the data was in place or a domain
   points here, the script starts the apps. Else it says that they may be stopped, and that Move Back starts them.
   A Servera that stays away is given up after three minutes, unless all was sent. The site is down meanwhile, an
   update of Servera takes about one, and a switch does not outlive a restart anyway.
   Until all is sent, stopping the command ends the switch; after that it only ends the command. Five minutes
   without a word from it while it sends fail the switch. A second command of the same switch refuses to run there
   while the first lives (`flock`), or the first could start the apps while the second copies.
9. **A command from before the switch stops working when the switch starts**, and none is made after it: it
   would write over what was written here since. The switch's own can be made anew until it runs, by whoever
   may switch.
10. **Everything starts as it was, while the script is there.** Dokploy's `application.start` gives an application
   one replica, and its `compose.start` does nothing for a Swarm stack (read in its source, v0.25 to v0.31). What
   does more, `application.reload` and `compose.redeploy`, also applies what was saved there and never deployed,
   and that can keep an app from starting. So when a switch fails, Servera uses `application.start` only, and the
   script gives each application and each app of a Swarm stack the replicas it had. For Move Back, for a switch
   without a command, and when the script does not come back within 30 seconds, an application with more replicas
   or Swarm settings is started with `application.reload`, and a Swarm stack with `compose.redeploy`, whose end
   Servera waits for. It then says that they run with the settings saved there. What was deleted there since is
   nothing left to start.
   An application may run on another server of the same Dokploy. The script finds no service of it, says so with
   each question, and Servera starts it as it does without a script. The script never claims that such an
   application runs again. What the script has started itself is not deployed once more when Dokploy
   answers again: that is left to Move Back.
11. **What was not imported is named**, before the command runs and at the end: it goes on running there, and may
    write to a database that has moved.

## Alternatives considered

- **Always a copy before and one with the switch**, as for Railway: there it costs a click, here a second
  command on another server.
- **A command that stays there and waits for the switch:** one command as well, but a root process on a
  production server for days.
- **Stopping and starting by command alone, without the key:** Move Back, and starting again after a lost
  connection, would need a person on that server while the site is down.
- **Trying before the switch whether the key may deploy:** we know of no
  call that tells it and changes nothing.
- **The script always starts the apps itself:** Dokploy would show them as stopped, and a stack's
  `compose.start` also puts right what the script does not know of.
- **Keeping the key until the move is finished:** one question less, for a key that opens all of Dokploy.

## Consequences

- The site is down from the moment the command runs until the domains point here: as long as the copy takes, and
  about a minute more. Each Redis takes 10 to 20 seconds of that however small it is: it waits five seconds before
  it gives out a dump, there and again for the backup here.
- Move Back does not bring back what was written here.
- The command does not come back until the switch is over. Whoever closes its terminal after everything was sent
  loses only the script's help where Servera cannot start the apps.
- Where the script started them, Dokploy shows an application as stopped until it is started there too. Move Back
  does that, with a key that may. The script tells Servera that they run, trying for about nine minutes if it is away, and
  the panel says so. The token for it is made from the switch and the installation's key, so that it also works
  after a restart; it can do nothing else.
- After a restart of Servera a switch is over. The script starts the apps if it still runs and the data was not
  all in place yet; otherwise they stay stopped on Dokploy until Move Back, with the key.
- A switch may copy for 12 hours. DNS and the certificates have half an hour of their own after that.
- Move Back deploys what was saved on Dokploy and never deployed, for an application with replicas or Swarm settings
  and for a Swarm stack. Its question and the guide say so. Dokploy does not tell that there is such a change, only
  that a deployment failed.
- `compose.start` and `compose.redeploy` start a whole stack, also a service of it that somebody had stopped by hand.
- A push to a repository that Dokploy deploys by itself starts an app there again.
- The command stops and copies only what the server it runs on can reach. It refuses, before anything stops, if a
  Compose stack has nothing there: its apps would go on writing on another server.
- A service of an imported stack that was itself left out of the import is not named, and goes on running during
  a switch with a copy.
- `internal/server/moveswitch_docker_test.go` runs the command against a Swarm with an application, a Compose
  stack and a Swarm stack where `SERVERA_TEST_SWITCH_DOCKER` is set.
