# 0056. Change sets

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

A saved change waits for the next deploy, and the dashboard said so: a blue bar counted the changes,
named variables and settings sections, and offered Deploy and Discard. It could not say which setting
changed or to what, who changed it, or why; a team could only deploy all of a service's changes or
none, and put back all or nothing. After the deploy nothing remained of the reason. Railway stages
changes and deploys them as a commit with a message, and its history keeps it.

Also, a deploy measured its changes against the deployment that was running, so they stayed blue
until the new deployment went live: pressing Deploy looked like nothing had happened.

## Decision

1. **Nothing new is stored until the deploy.** What waits is still computed: the saved settings and
   variables against those of the deployment they would replace. A stored staging area would need
   every edit path (API, CLI, MCP, config as code, the importer) to write through it, and could drift
   from the settings themselves.
2. **Settings are compared one by one.** The four sections a deploy applies are flattened into
   dotted paths (`deploy.replicas`) with their old and new values; unset, empty, zero and false are
   the same. The update window applies without a deploy and is left out (ADR 0053). Variables stay
   names only: a value is never returned.
3. **Who made each change comes from the audit log**: the last entry since the deployment that set or
   removed the variable, or that saved a new value for the setting. Configuration and variable
   entries now record their environment for this; older entries are not attributed.
4. **One change can be put back**: the discard request takes variable keys and setting paths and
   restores only those. A removed variable that was sealed comes back sealed (the deployment's
   variable snapshot now names its sealed keys).
5. **A deploy of reviewed changes is a change set**: who deployed it, an optional note (at most 500
   characters), and what each service changed, with values for settings and names for variables.
   Each deployment it started points at it and carries the note. A set whose deploys all fail to
   start is not kept. Listed services without a detectable change (a first deploy, a bucket) are
   deployed too.
6. **Apps deployed together go live in reference order.** An app's deployment waits, as it already
   did for the databases it references, for the apps of the same change set whose variables it uses;
   apps that reference each other, directly or not, do not wait for one another. A deployment knows
   its change set from its creation, so the deployer never starts one before it can see the set.
   The wait looks at the newest deployment on its way, not the live one, so an app also waits for a
   database being redeployed.
7. **Changes stop waiting when their deployment starts.** They are measured against a newer
   deployment on its way, if there is one; if it fails they wait again, since they never ran. The
   canvas shows that deployment's state on the card while the running one still serves.

## Alternatives considered

- **A staged-changes table**, edits held until applied (Railway's model). Rejected for now: every
  writer would have to know about it, and "saved" would stop meaning "this is the service's setting".
  Computing the difference gives the same review without a second source of truth.
- **Per-field history in its own table.** The audit log already records every edit with its author.

## Consequences

- The canvas bar and the service's bar open a review: each change with before and after, who and
  when, a Put back button, a service left out of the deploy, and a note. Deploy deploys them as one
  set; the Activity popover lists sets with their note, author and changes, and a deployment shows
  its note.
- The canvas counts each setting and variable once, as the review does.
- A volume added since the deployment is listed with the settings, as `volume` with its mount path, because
  only a deploy mounts it. Putting it back removes it; one that a server has already is no change.
- An edit made outside Servera's API (a database restore of the control plane) is not attributed.
