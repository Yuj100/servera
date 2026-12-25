# 0135. Replicas that follow the CPU

- **Status:** Accepted; not built yet, after 1.0
- **Date:** 2026-12-25
- **Related:** [0031 Surviving the loss of a node](0031-surviving-a-node-loss.md),
  [0060 Overlap and draining](0060-overlap-and-draining.md), [0067 Functions](0067-functions.md),
  [#271](https://github.com/servera-build/servera/issues/271)

## Context

A service runs the number of replicas somebody typed. When its load changes during the day, it either has enough for
the busiest hour all day, or somebody changes the number and deploys. ADR 0031 left replica autoscaling as its third
step, with a record of its own.

Four things in the code today stand in the way:

- **The number is a setting.** The planner reads it from the deployment's frozen settings, in several places. A number
  that Servera changes cannot live there: the next deployment would set it back.
- **A replica takes traffic while it starts.** For a live deployment, the edge and the private address lead to every
  replica, healthy or still starting. That is harmless while the number never changes under a live deployment.
- **A stopping replica is not taken out of the routing first.** The switch between two deployments does that, not the
  removal of one replica.
- **"No load" and "not known" look the same.** An agent reports a replica's CPU as a percentage since its last look.
  The first one after a start is 0, and so is one it could not read.

## Decision

### What a person sets

1. **A new optional setting, `deploy.autoscale`,** with `maxReplicas` (2 to 50) and `cpuPercent`, the use of a
   replica's CPU limit to aim at (30 to 80, 70 unless set). It is off without it. Above 80 there would be no room to
   notice too much: a replica never uses more than its limit.
2. **`deploy.replicas` keeps its place and becomes the fewest.** So everything that knows only that setting, such as
   an older app, `numReplicas` in a Railway file or `servera scale 3`, still means something sensible: at least so
   many. It is never below one. Where one of them sets it above the most, the most counts as that number too, as for
   the instances of a function: nothing fails, and the service runs that many.
3. **It needs a CPU limit.** Saving one without the other is refused, with that reason. A percentage of the server
   would change its meaning with every service that moves in beside it.
4. **Not for everything.** A cron job, a database, a service with a volume and a function with `deploy.scale` cannot
   have it. An image that declares where it keeps data gets a volume by itself only when it runs one replica; a
   service with autoscaling counts as one with several there.
5. **Previews run the fewest.** They are for looking at, and many can be open at once.

### Where the number lives

6. **The number that runs is the deployment's, not a setting.** It is stored beside `replica_nodes`, and one function
   answers for every part of the control plane how many replicas a deployment runs. Nothing else reads the setting for
   that.
7. **It is therefore never a change.** Review Changes, `servera.json`, `servera.ts`, `servera config` and a project
   saved as a template carry the fewest, the most and the target, never the number of the moment. No deployment can
   set it back by accident, because there is nothing to set back.
8. **A new deployment starts with as many as run at that moment,** within its own fewest and most. It reads the number
   when its containers are about to start, not when it is queued, since a build can take longer than a rush. This
   holds for a push, a rollback, a move and a recovery alike. Where a person has changed the fewest or the most and
   more run than the new most, it starts with the new most, and with the new fewest where fewer run. Nobody is asked.
   Without `deploy.autoscale` it starts with `deploy.replicas`, as today.
9. **What a person sees in Scale:** Replicas shows "2 to 6, 4 now". Under it stands the last change with its reason,
   "3 to 4 at 14:05: CPU at 86% of the limit for 2 minutes", or why there is none: at the most, no server has room, or
   still measuring. The API has the same as an `autoscaling` object on the deployment, and Activity lists each change.
   The settings themselves are edited and deployed as all others are.

### How it decides

10. **The control plane decides, from CPU time and not from percentages.** Agents add each container's total CPU time
    to their report. The control plane takes the difference between two reports it has itself received. Each comes
    with the time it was read, so a late report changes nothing. With fewer than two there is no value, which is not
    the same as zero. A container that started again begins anew. An agent that does not send it yet leaves its
    services at the number they have, and Scale says that the server needs an update.
11. **The rule,** checked every 15 seconds, with *n* replicas and the target *T*:
    - **Up,** when the average use has been above 1.1 × *T* over 2 minutes: to as many as would bring it to *T*. Then
      it waits until the new ones are healthy and have been measured as well.
    - **Down,** by one, when the same load on *n* − 1 replicas would have stayed below 0.8 × *T* for 10 minutes
      without a break. Every change starts the 10 minutes again.
    - The first minute of a replica's life does not count, because many apps use a lot of CPU to start.
12. **At a steady load it settles.** After a step down each replica is below 0.8 × *T*, and up needs 1.1 × *T*. After
    a step up to the smallest number that reaches *T*, one fewer would be above *T*, and down needs less than 0.8 ×
    *T*. So neither step can bring about the other. A load that swings faster than 10 minutes keeps the number of its
    peaks. The figures are constants in one place, not settings, and the test below may still move them.
13. **Nothing shrinks because Servera restarted.** The number is in the database, and what was measured is not. After
    a start, both rules wait for a full window of new readings. For 10 minutes nothing goes down, and what runs keeps
    running.
14. **What is not known never counts as idle.** While a replica is not healthy, or its server is silent, nothing goes
    down. Up is still decided, from the replicas that are measured: an app can fail its health check because it has
    too much to do, and that is when it needs help.

### How a replica comes and goes

15. **Coming:** it is placed as in ADR 0031, on the server with the most free memory of those that run none yet, and
    shares one only when every server has its replica. The image is copied there first. It gets traffic, by domain and
    by private name, only once it is healthy. The replicas that run are not touched. The pre-deploy command does not
    run again.
16. **One that does not become healthy** within the health check's time is taken away, and nothing is added for 10
    minutes. The deployment stays live and is not marked as crashed for it, as it would be today when that replica is
    the only one on its server. Scale says what happened and leads to its log.
17. **Going:** one goes from the server that runs the most of them, and there the one added last. Where servers run
    equally many, it is the one added last of all. So the service stays spread as ADR 0031 wants it. It goes in the
    way a previous deployment goes: out of the routing on every server, the overlap, then SIGTERM and the draining
    time. The others keep their numbers, which are part of their containers' names, so none of them starts again. The
    next one added takes the free number.
18. **Full servers:** a replica is added only on a server that has as many CPUs as its limit, since Docker starts none
    there otherwise, where its memory fits, by its limit or by what the largest of the others uses, and where the CPU
    it is expected to use leaves the server below 90%. Where a workspace has limits
    ([#272](https://github.com/servera-build/servera/issues/272)), a replica has to fit in them too. Otherwise nothing
    is added, and Scale says so. That is no alert: the service still answers.

### Who goes first

19. **A lost server, then what a person does, then the autoscaler.**
    - *A lost server:* recovery (ADR 0031) deploys the service again with the number it had. The autoscaler does not
      try to replace lost replicas itself.
    - *A drain, a move or a deploy:* from the moment the new deployment's containers start until the previous one is
      gone, the autoscaler changes neither. While it still builds, the live one goes on being scaled. A server that
      takes no new work gets no replica.
    - A change is written only if the deployment is still the live one, in the same transaction. If another came
      first, the change is dropped and decided anew.
20. **One place knows who scales what.** For each deployment the function of point 6 says whether its number is fixed,
    the autoscaler's or a function gateway's, and never two at once. A function with `deploy.scale` keeps its gateway:
    it starts instances from none within a second, by requests in flight, without asking the control plane, and a
    round trip there would be on the path of a request (ADR 0067). What the control plane decides for it is what it
    decides now, the bounds. A function that is always on is a service like any other and can have `deploy.autoscale`.

## The test it is not done without

`scripts/autoscale-test.sh`, on two servers, with an app that uses a known amount of CPU for each request:

- **Steady:** a load that needs between two and three replicas, for 30 minutes. The number is reached and then does
  not change again.
- **Swinging:** a load that doubles and halves every 3 minutes. The number stays at that of the peaks.
- **Up and down:** from the fewest to the most and back, with **no failed request**, by domain and by private name.
- **Restart:** the control plane restarts under load, and once while idle. The number does not go down for 10 minutes.
- **A lost server and a drain** in the middle of a rise: the service ends with the number it needs, and never has two
  deployments scaled at once.
- **A deploy under load** starts with the number that runs, and with the new most when that is lower.
- **Which one goes:** three replicas on two servers become two, one on each.

The rule itself is a function without a clock or a network, and is tested on recorded and random loads.

## Alternatives considered

- **Writing the number into `deploy.replicas`.** The smallest change, and wrong each time somebody deploys, puts back
  a change or applies a file.
- **A new deployment for each change.** Replicas that work would be replaced for no reason, and the list of
  deployments would fill with entries nobody made.
- **Memory as a second target.** Many runtimes do not give memory back: it would be a way up without a way down. It
  can follow when somebody shows a service that needs it.
- **Requests in flight, as functions do.** The better measure for some web apps, but the edge would have to count them
  for every service, and a worker has none. CPU is measured already.
- **The agent decides.** It sees only its own replicas, and they are spread over servers.
- **The control plane decides for serverless functions too.** Their first request would wait for a round trip, and
  none would start while the control plane restarts.
- **Changing the CPU limit instead of the number.** It ends at the size of one server, and most runtimes read their
  number of CPUs only when they start.
- **Ordering a server when all are full.** Left out: one that runs replicas is in the way of requests, unlike a build
  server (ADR 0133). It would need a record of its own.

## Consequences

- With one server it helps where the CPU limit is what holds an app back. It adds no hardware.
- An app that runs on one core, as most Node.js apps do, never gets near a limit of two CPUs, and so never gets a
  second replica. The setting says so where the limit is above one, and the guide advises one CPU for such an app and
  more replicas.
- Each replica opens its own connections to the database. The guide says so, with pooling (ADR 0062) as the answer.
- An app that keeps sessions or files in its container breaks with a second replica, as it does today. The setting
  says so where it is turned on.
- A rush shorter than about two minutes is over before a replica is ready. For that, the fewest has to be higher.
- Health before traffic, and routing before stopping, are new for a replica of a live deployment. A replica that
  restarts after a crash can use the same later.
- It comes after 1.0. An older agent and an older app keep working: one reports no CPU time, the other does not send
  the setting, which keeps it.
