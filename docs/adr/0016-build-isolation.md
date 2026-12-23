# 0016. Build isolation

- **Status:** Accepted
- **Date:** 2026-12-07

## Context

Builds run untrusted code (the repository's Dockerfile, Railpack's install and build steps) on the
same node as the agent, which holds the node token, the mesh key and backups in
`/var/lib/servera`. A security review found five ways a hostile repository could reach beyond its
own build:

1. Symlinks in the source were followed by the agent itself while preparing the build (the root
   directory, the Dockerfile, `railway.json`, and every file Railpack reads such as `Procfile`), so a
   symlink to a node file could turn its content into the image's start command.
2. The Git credential was sent in a global HTTP header, so a submodule on another host received it;
   the static `SERVERA_GITHUB_TOKEN` was also sent for repositories that are not on GitHub.
3. All builds shared one cache namespace: a `RUN --mount=type=cache` (or Railpack's caches) could
   read and poison another service's dependency cache.
4. A `# syntax=` line hands the whole build to a frontend image of the author's choice, which can
   use any cache mount on the builder.
5. BuildKit listened on TCP without authentication on the control plane's network, and RUN steps
   shared that network: a build could reach the database, the agent and BuildKit's own API
   (including other builds' history and build arguments).

## Decision

- **Escaping symlinks are removed** after checkout or upload, before anything reads the source:
  every symlink that resolves outside the source is deleted and named in the build log. Links
  inside the source and dangling links (nothing can be read through them, such as `/app/...` paths
  that only exist in the image) stay. The root directory and the Dockerfile are resolved and must
  stay inside the source.
- **Credentials are scoped:** the header is configured for `https://<host>/<owner>/` only, only
  HTTPS remotes are allowed for the repository and its submodules (`protocol.allow=never`,
  `protocol.https.allow=always`), the control plane never sends a GitHub token for another host, and
  repository URLs with embedded credentials are rejected.
- **Caches are per service:** Railpack's cache key is `servera-<service id>`, and every Dockerfile
  cache mount gets an id under the same prefix (an explicit `id=x` becomes
  `servera-<service id>/x`). BuildKit adds the prefix itself, as its cache mount namespace
  (amended below).
- **Only the built-in Dockerfile frontend runs:** `# syntax=` lines are ignored (logged), by setting
  the frontend's `cmdline` attribute, which disables forwarding to another frontend image.
- **BuildKit is private to the agent:** it listens on a unix socket in a volume shared only with the
  agent, and runs on its own network `servera-build`, so RUN steps reach the internet but not the
  database, the agent or the control plane's internal names.

## Alternatives considered

- **Failing builds that contain escaping symlinks:** safer to reason about, but breaks repositories
  with absolute links meant for the image (`/app/node_modules/...`). Removing only links that
  resolve to an existing node path keeps those working.
- **Requiring users to prefix cache ids (Railway's approach):** pushes a security property onto every
  Dockerfile author and fails open when they forget. A prefix added for them is transparent.
- **A BuildKit daemon per build or per project:** the strongest isolation, but it loses caching across
  builds and costs a daemon start per build. Rootless BuildKit and per-build sandboxes stay on the
  hardening list for multi-tenant installations.
- **TLS client certificates for BuildKit over TCP:** more moving parts (CA, rotation) for no gain
  while the agent and BuildKit always run on the same host.

## Consequences

- Dockerfiles that need a newer or experimental frontend (`docker/dockerfile:1-labs`) get the
  frontend bundled with BuildKit (v0.35); BuildKit upgrades bring new Dockerfile features.
- Each service starts with a cold cache once, and services no longer share downloaded packages, nor
  the layers of the commands they have in common (amended below).
- The control plane's API port is published on the host for health checks, and Docker routes to
  published ports from any container. That is the same public API the edge serves, with the same
  authentication, so it gives a build nothing it could not get from the internet.
- `scripts/security-test.sh` checks all of the above against a running installation.

## Amendment: BuildKit scopes the cache mounts, and layers are per service (2026-12-23)

The agent used to rewrite the ids in the Dockerfile's text before the build. Text is not what
BuildKit mounts: it takes quotes away, fills in variables and adds the `ONBUILD` lines of base images
first, and a mount written in one of those ways kept the id it named. The agent now passes the prefix
as BuildKit's cache mount namespace (`BUILDKIT_CACHE_MOUNT_NS`), which BuildKit puts in front of every
cache mount's id after all of that, and the Dockerfile is built as it is written. A service variable
of that name has no effect.

Parsing the Dockerfile in the agent was the alternative. It would have had to refuse what only the
build knows (a variable in a mount), and could not have seen a base image's `ONBUILD` lines.

The ids change with it, so every Dockerfile cache mount starts empty once, at the first build after
the server's agent is updated. BuildKit removes the old ones as it does any cache that is not used.

A cache mount of its own was not enough. BuildKit reuses the layer a command made wherever the same
command runs on the same input, and does not count what was in the command's cache mounts and secrets,
which are the service's. A layer made with one service's cache could so end up in another's image. It
does count the names of a command's extra hosts, so every command of a build now gets one that is
named after the service (`servera-<service id>`, in the build's `/etc/hosts` only): through the
frontend's `add-hosts` option for a Dockerfile, and in the build's definition for Railpack, which has
no such option. What only depends on its input is still shared: base images and copied files.

- *A build argument or a variable* would reach the image, or only the steps after its `ARG`.
- *The build container's host name* counts as well, and some packages write it into what they install.
- *Only commands with a cache mount or a secret* could be named. A rule with exceptions has to be kept
  right with each new kind of mount, for a saving that only services with the same source would see.

So every command runs once more at the first build after the update, and two services built from the
same source each run it: the second one's first build takes as long as the first one's, and both keep
their layers within the build cache's limits.
