# 0134. Limits per workspace

- **Status:** Accepted; not built yet, after 1.0
- **Date:** 2026-12-25
- **Related:** [0041 Pull request previews](0041-pull-request-previews.md), [0042 Workspaces](0042-workspaces.md),
  [0056 Change sets](0056-change-sets.md), [0067 Functions](0067-functions.md),
  [#272](https://github.com/servera-build/servera/issues/272)

## Context

A workspace keeps people apart, but not what they use. Servers are shared by all workspaces, and ADR 0042 left limits
per workspace for later. A service can have a CPU and a memory limit, but its members set it themselves, and they add
as many services as they like. So one client of an agency can fill the disk that the others' databases write to, and
nothing says so before the server's own disk alert.

This is about people who share an installation and know each other. It is no protection against somebody who means
harm: containers share a kernel, and nothing here changes that.

## Decision

1. **An administrator of the installation may give a workspace a limit** for CPU, for memory and for disk, each on its
   own and none by default. The workspace's own owners and admins see it and cannot change it. Only an administrator
   makes workspaces, so nobody gets around a limit by making another. The workspace that holds extensions has none.
2. **CPU and memory count what is given out, not what is used.** For each service in each environment that is its
   limit times its replicas: one replica with a volume, the most instances for a function that follows its requests. A
   service counts while it has a deployment that is live, crashed or on its way, and also while it sleeps, because the
   next request wakes it. A cron job counts between its runs too. A standby is a service and counts as one. Builds and
   the short-lived containers of Servera's own work do not count.
3. **A service without a limit gets a default.** Whoever sets a workspace's CPU or memory limit also sets the default
   for a service, for each of the two.
   - It is written into a deployment when it is queued, beside the settings the person saved, as Postgres's start
     command is. It is therefore no change that waits for a deploy, and nothing that runs is restarted or cut down
     when a limit is set.
   - A deployment from before the limit keeps running without one and counts as the default.
   - A deployment keeps the default it was made with and counts as that. When the default is changed later, the next
     deployment takes the new one. If the services would not fit the workspace with a larger default, the dialog says
     so before it is saved.
   - The service's settings show the default as its limit, with where it comes from. A member can write another one,
     larger or smaller, and that one counts.
   - A default below what a service uses would have it killed for memory at its next deploy, long after the limit was
     set. So the dialog lists the services that use more than the default now, databases first, before it is saved.
4. **A deployment is asked one question: does the workspace fit with it?** It goes ahead when the total fits the
   limit, or when it asks for no more, of either, than what the service has now. The second half is for a limit set
   below what is given out: a fix, a redeploy and a rollback to a deployment of the same size still go through. A
   rollback to a larger one is refused like any other, before it puts the old settings back. A restart of what runs is
   no deployment and is never asked. A service that was stopped has nothing now, and others may have taken its room
   since: starting it again is a deployment, and is asked for all it needs.
5. **A service counts once while two of its deployments run side by side.** It counts as the larger of the two until
   the change-over ends. The larger, and not the new one: if the new one is smaller and fails, the old one goes on,
   and its room must not have been given away.
6. **What Servera does to keep something running is never refused:** recovery from a lost server, a move between
   servers and its way back, the restore of the last live deployment after a failed one, and the end of a rebuild or
   restore that has begun. They repeat what was there. What a person starts and Servera then carries out in steps (a
   standby, a restore into a new service, something deleted that is put back) is asked at the start, before anything
   is made.
7. **Several services at once are added up first.** A change set, a template, a Compose file, an import and an
   environment copied from another are refused whole, before anything is created, rather than half of them starting.
8. **Disk counts the measured size of the workspace's volumes,** in all environments. Agents measure it every five
   minutes.
   - At the limit, no service and no volume can be added. What exists runs, is deployed and gets its backups restored
     in place as before.
   - **Bringing data back is never refused for disk.** A database restored to a point in time comes as a new service,
     and somebody who has just lost data must not have to make room first. Its CPU and memory are asked for, as in 6.
   - A volume that Servera makes itself, because an image declares where it keeps its data, is made anyway: without it
     the next deployment would empty that folder.
   - Volumes of deleted things count while they can still be put back: they take the disk. The page shows them on
     their own, because removing them for good is often the quickest way to room.
   - Backups, images, build cache, logs, buckets and the copy a move leaves on the old server do not count.
   - **It is not a wall, and no page calls it one.** What exists can write past it. The dashboard says "No new
     services or volumes above 50 GB", not "at most 50 GB".
9. **It warns before it refuses.** Below 10% of a workspace's disk limit left, the administrators get
   `workspace.disk_low`, and `workspace.disk_ok` above 15%, as for a server's disk. CPU and memory have no alert: they
   change only when somebody deploys, and that person is told at once.
10. **Members see it before they run into it.** The workspace's rows in Settings → People get one line, only where a
    limit is set: "Memory: 3.5 of 4 GB given out". Its page lists what takes the most. Review Changes says when what
    waits would not fit.
11. **A refusal says what to do, and is never silent.** The API answers 409 with the new code `workspace_limit`, and a
    text such as: "Acme may give out 4 GB of memory. 3.5 GB is taken, and api asks for 1 GB. Lower its limit or its
    replicas, or ask an administrator for more." Where nobody waits for an answer, as after a push, the refusal is a
    failed deployment with that text, so it is on the service and on the commit. What was live stays live.
12. **A preview is asked as a whole, before its environment is made.** When there is no room, the preview waits, as it
    does today above the project's number of previews, and the pull request gets a comment that says why. It is tried
    again whenever the project's previews are brought up to date. The comment names no figures of the workspace: a
    pull request may be public.
13. **A project that moves into a workspace has to fit there,** by CPU, memory and disk. Otherwise a member of two
    workspaces could carry one past its limit.
14. **One place decides.** The check runs in the transaction that writes the deployment, the service or the volume,
    with the workspace's row locked before the project's. So of two requests for the last gigabyte one gets it, and
    the dashboard, the API, the CLI, agents and pushes all meet the same rule. The limits are columns of the
    workspace, empty for none. An older release that runs after a failed upgrade ignores them.

Limits for a project are left out. They can use the same check later, when somebody misses them. Replica autoscaling
([#271](https://github.com/servera-build/servera/issues/271)) will ask the same question before it adds a replica.

## Alternatives considered

- **Limits per project first.** Whoever may create a project gets around them with a second one.
- **Refusing a service that has no limit.** Setting a limit for a workspace would break the next push of every service
  in it, with an error its members did not cause.
- **Counting what is used, not what is given out.** Use changes by the minute, so whether a deploy goes through would
  depend on when it is made, and services that fit while idle would not fit under load.
- **One cgroup per workspace.** The kernel would hold the total, and services could share it freely. It holds on one
  server only, and a workspace's services are spread over several. At the limit the kernel kills some process of the
  workspace, not the one that grew.
- **Quotas of the filesystem.** A real wall, but it depends on what each server's disk was formatted with, and a
  database that cannot write is worse than a disk fuller than agreed.
- **Stopping services above the disk limit.** It takes an app down for something its visitors did not do, and frees
  nothing.
- **Refusing every deployment while over the limit.** A fix, which is often what would free the room, could not be
  deployed.
- **Servers of its own for a workspace.** The strongest separation, and a different decision: ADR 0042 leaves it open.

## Consequences

- An installation without limits runs as before. No query on its way to a deployment is added but one for the
  workspace's limits.
- A workspace can be over its limit: after a limit is lowered, and for disk at any time. The page says so plainly, and
  the total only goes down from there by CPU and memory.
- Limits given to workspaces may add up to more than the servers have. Servera does not refuse that. An administrator
  may count on not everybody using all of theirs.
- A volume measured every five minutes can pass the limit by what is written in between, and a new database starts at
  almost nothing and grows later.
- Members meet a rule they did not set. The texts of the refusals are part of the feature and are tested as such.
- The code comes after 1.0. It needs tests for two deployments at once, for a limit below what is given out (a fix, a
  smaller and a larger rollback, a restart, a stopped service that starts again), for a failed change-over, and for
  each way in: push, change set, template, import, preview, standby, restore and move.
