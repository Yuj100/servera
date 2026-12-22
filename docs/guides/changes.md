# Changes

A change to a service's settings or variables is saved at once and reaches its containers on the
next deploy. Until then its card on the map says in blue how many changes wait, and a pill at the foot
of the window counts them all: **2 changes · Review · Deploy**. In a service the same pill is there for
that service alone.

## Review

**Review** lists what waits, service by service:

- a **setting** with its value in the running deployment and the saved one, `1 → 3`, or
  `Not set → /health`;
- a **volume** that was added since, with its mount path, because only a deploy mounts it. Putting it
  back removes it;
- a **variable** by name, added, edited or removed. Its values are never shown here, but one that leads to
  another service says where it led and leads: `PostgreSQL → PostgreSQL (22 Dec, 11:56)`;
- a **shared** variable the same way, once for all the services that use it;
- who made the changes and when, as the [Activity Log](workspaces.md#activity-log) recorded it.

**Put Back** (↶) restores one change to what the running deployment has, and nothing is redeployed.
A removed sealed variable comes back sealed. Shared variables belong to every service: change them
under **Variables** in the project's Settings, which their heading opens. **Discard All…** puts
everything else back at once.

Untick a service to leave it out of this deploy; its changes keep waiting.

## Deploy

**Deploy** on the pill (⇧↵) deploys everything that waits. In Review, **Add Note** says what it is for.
The services are deployed together as one **change set**: **Activity**, on the project's
[Health](observability.md), lists it with its note, who deployed it and what changed (press it for
the list), and each of its deployments shows the note. What could not be deployed is said where you
pressed Deploy, and keeps waiting.

Services that reference each other go live in that order: an app waits for the apps and databases
of the same deploy whose variables it uses ([order](variables.md#references)).

The moment a deploy starts, its changes stop waiting: an amber light runs around the card while the new
deployment is built and started and the running one keeps serving. If the new deployment fails, its
changes wait again, because they never ran.

## Sync from another environment

To bring what you tried in staging to production, open production, press its name in the bar, then
**Sync production From…**. The dialog's title names the environment it copies from; press the name
to take another one. Every difference is listed by service: settings with production's value and
the one it gets, variables by name (added, edited, removed), and shared variables.

New settings and new variables are ticked; the branch, replicas, resources, a variable whose value
differs (a test key and a live one) and a variable only in production are not, since they usually
differ on purpose. Tick what you want, or a whole service at once, and **Copy**: all of it is copied,
or, when something in it cannot be, nothing. Nothing is deployed: the copies wait in production, to
review and deploy as above. A sealed variable is never copied; it is listed so you remember to add it
by hand.

Members and up can copy. A viewer sees the same list, to compare two environments.

## API

| Request | What it does |
|---|---|
| `GET /projects/{id}/changes?environment=` | every service with changes waiting, each setting with `from`, `to`, `by` and `at` |
| `POST /services/{id}/changes/discard?environment=` `{keys, paths}` | puts back only those variables and settings; with neither, all of the service's |
| `POST /projects/{id}/changes/deploy?environment=` `{services, message}` | deploys the listed services (every service with changes when none is listed) as one change set |
| `GET /projects/{id}/change-sets?environment=` | the environment's change sets, newest first, 30 at a time (`before` for older) |
| `GET /projects/{id}/environments/compare?from=&to=` | what differs between two environments, with what a sync suggests |
| `POST /projects/{id}/environments/sync` `{from, to, services: [{serviceId, paths, keys}], shared}` | copies the chosen settings and variables into `to`; nothing is deployed |

See [ADR 0056](../adr/0056-change-sets.md) for how changes are found and attributed, and
[ADR 0057](../adr/0057-environment-sync.md) for sync.
