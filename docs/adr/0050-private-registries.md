# 0050. Private container registries

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

A service can run a Docker image, but only one anyone can pull: Servera sent no credentials, so an
image on a private GitHub, Docker Hub or GitLab registry, or on a company's own registry, could not be
deployed at all. Railway offers registry credentials per service, and a project that moves from
Railway with a private image stopped at its first deploy. The image update check (ADR 0029) could not
see private images either.

An image is pulled in four places: by a node when a deployment starts, by a node that recreates or
moves a container later (the deployment runs by digest, but a new server has no copy), by a node that
runs a one-off container from it (a pre-deploy command, a cron run), and by the control plane, which
asks the registry what a tag names now and reads an image's configuration (Compose import).

## Decision

1. **Credentials belong to the workspace, per registry or namespace.** A set is a registry
   (`ghcr.io`), or a namespace in one (`ghcr.io/acme`, `docker.io/acme`), with a username and a
   password or token. An image is pulled with the set whose registry is the longest prefix of its
   repository's full name, at a slash, so `ghcr.io/acme` comes before `ghcr.io` and `ghcr.io/acme-x`
   matches neither of them as `ghcr.io/acme`. One token serves every service that runs an image
   from there and is changed in one place, which per-service credentials (Railway's) do not allow.
   A project moved to another workspace pulls with that workspace's credentials.
2. **The token is sealed and never read back.** It is stored with the installation's secret box, as
   Git tokens and notification channels are, under an additional-data label of its own; the API
   returns the registry, the username and how many services each set pulls for, never the token. A
   change with an empty token keeps it.
3. **A node gets the token only to pull, in memory.** It travels as Docker's `X-Registry-Auth` in the
   request that pulls (inspect at deploy, one-off runs) and in a workload of the desired state, outside
   the workload's hash: a new token does not restart anything, it is used by the next pull. Nodes do
   not log it and do not write it to disk; Docker keeps no login after an authenticated pull.
4. **The control plane signs in with it too**, for the image update check and for reading a private
   image's configuration on Compose import. A token obtained with credentials is cached under them,
   never handed to an anonymous request or another workspace's.
5. **Saving signs in first.** Adding or changing a set signs in to the registry as `docker login`
   does; a refused sign-in is reported in words with what to do (the scope a GitHub token needs, a
   GitLab deploy token), and nothing is saved. **Save Anyway** saves without it, for a registry only
   the servers can reach.
6. **Members see, admins change.** Members and up list the sets (it explains what a service pulls
   with); owners and admins add, change and remove them. Viewers and restricted API tokens do neither.
7. **A refused pull says what to do.** Without credentials it says the image is private or missing
   and where to add them; with credentials it says the saved ones were refused. Railway imports name
   a service whose image needed credentials, since Railway does not give out the password.

8. **A server's copy is not a way around the registry** (added 2026-12-25). Docker keeps one copy of an
   image for everyone on the server, so a deployment runs the copy only when its workspace may have
   it: the registry hands the image over to it, now, or the workspace ran that same image (its
   digest) before. A registry that cannot be asked (it is down, or limits pulls) lets a copy run
   unless another workspace signs in to it. The control plane knows the workspaces and sends what the
   workspace may use (`copies`); the agent knows the copies and decides. Nothing changes with one
   workspace, for what an installation's administrator deploys, or for an image without a registry's
   digest: the servers, and what is built or loaded on them, are the administrator's.

## Consequences

- With several workspaces, a member who deploys an image that is in no registry, built on the server
  in Docker's containerd store (which gives every image a digest), is refused the first time. An
  administrator deploys it once; from then on the workspace has run it.
- Builds do not use the credentials yet: a Dockerfile whose `FROM` names a private image fails. That
  needs the credentials in BuildKit's session and is left for later.
- Registries whose tokens expire within hours (AWS ECR, Google Artifact Registry with short-lived
  tokens) need a token refreshed from outside; a long-lived key (Artifact Registry's `_json_key`)
  works as a password.
- Docker Hub credentials for `docker.io` also lift the anonymous pull limit for every Docker Hub image
  in the workspace, as a side effect.
- The control plane's check runs from the control plane: a registry it cannot reach is saved with
  Save Anyway, and its images still pull on the servers that reach it.
