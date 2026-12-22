# 0110. An image brings its volume

- **Status:** Accepted
- **Date:** 2026-12-22

## Context

Many images say in their Dockerfile where they keep their data (`VOLUME /app/data`). Docker gives such
a folder a volume without a name, which goes with the container. Every deployment makes a new
container, so an app such as Uptime Kuma lost everything at its second deployment, and no screen said
that it would.

## Decision

When a deployment runs an image that declares data folders, the service gets a volume at each of them
before its container starts, backed up like one a person adds (of several, the first: ADR 0035). Only an app of one replica without a
schedule gets one, and only when it never had a volume in that environment: a volume that somebody
chose, moved or deleted stays their decision. Folders for passing things (`/tmp`, `/run`, `/var/cache`,
`/var/log`) are left out, and so are folders inside another one. The deployment's log says what was made.

## Alternatives considered

- *Say it and ask.* The first deployment is the only good moment, and whoever does not read the note
  loses data. A volume that is not needed costs nothing and can be deleted.
- *Keep Docker's nameless volume.* It cannot be backed up, moved or put back.
- *Copy what the old container holds* into the new volume of a service that runs already. The folder may
  be written to while it is copied, and it would happen without being asked for. The upgrade notes say
  what to do instead.

## Consequences

- A service with a volume stops for a moment when it is deployed and stays on one server, as with any
  volume; one with several volumes cannot be moved yet.
- To run several replicas, the volume is deleted first.
- An app built from a repository is not looked at: whoever writes its Dockerfile can add the volume.
