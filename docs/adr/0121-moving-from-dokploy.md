# 0121. Moving from Dokploy: a reader of its own, one importer

- **Status:** Proposed
- **Date:** 2026-12-24

## Context

A Railway project comes over in one request and moves in guided steps ([ADR 0025](0025-moving-from-railway.md)).
People on Dokploy recreate every service by hand. Dokploy's API gives out what an import needs, variables
and database passwords included, to a key its owner makes.

The move has three parts, as agreed in [#224](https://github.com/servera-build/servera/issues/224):
importing the project, copying the data, and the switch. This decides the first. Copying the data gets an
ADR of its own.

## Decision

1. **A reader per source, one importer.** A reader turns what its source's API answers into the
   `ImportPlan` there is today: what comes over, what does not, and why. Creating the project from a
   plan, checking its domains and recording the move are the same code for both. Only what this needs is
   taken out of `importer.go` and `migration.go`, in a commit of its own that changes nothing for Railway;
   `scripts/import-test.sh` passes before and after it.
2. **Only an administrator of the installation starts it**, for the list of projects and the preview as
   well as the import. The address is typed by a person, called by the control plane, and often private.
3. **What the control plane asks for.** Only `GET` requests, to fixed paths under the address given, with
   the key in the `x-api-key` header. No redirect is followed. Each request has 20 seconds and 8 MiB, the
   whole reading 60 seconds. An error shows Dokploy's status, never its answer or the key. Plain HTTP
   only on a private network, by the rule for Git servers ([ADR 0044](0044-gitlab-gitea-forgejo.md)): the
   answers carry every secret of the project.
4. **The address and the key are kept with the move**, the key sealed as Railway's token is
   (`migrations.token_enc`), never returned or logged, and dropped when the move is finished or on
   request. `migrations.source` becomes `dokploy`; the address gets a new column. The Railway columns and
   the API's `railwayId` fields stay as they are, and a `sourceId` beside them serves both.
5. **An environment becomes an environment, and a service exists only in its own.** On Dokploy, `web` in
   production and `web` in staging are two services with nothing in common but the name. They stay two
   here; the second gets its environment's name (`web-staging`).
6. **What becomes what:**

   | Dokploy | Servera |
   |---|---|
   | application from GitHub, GitLab, Gitea or a Git URL over HTTPS | the repository, branch, directory and watch paths |
   | application from an image | the image; the login of a private registry is added by hand |
   | Nixpacks, Railpack; Dockerfile; static | Railpack; Dockerfile; static |
   | Postgres, MySQL, MariaDB, MongoDB, Redis | the managed database, with its user, password and database name, empty |
   | Compose, written in Dokploy | its services, through the Compose import ([ADR 0038](0038-docker-compose-import.md)) |
   | domain for a whole host; `*.sslip.io` | a custom domain; a generated one |
   | volume, bind mount | a volume at the same path, empty |
   | replicas, CPU and memory limits, command | the same |

7. **Private names keep working.** Dokploy's apps find each other by a generated name such as
   `postgres-a1b2c3`. It becomes an alias of the service, so a `DATABASE_URL` stays as it is.
8. **References are filled in.** Dokploy gives a service only those project and environment variables it
   names (`${{project.X}}`, `${{environment.X}}`), while a shared variable here reaches every app of the
   environment. So the value is written into the service's own variable, and no app starts with a
   variable it did not have. `${{X}}`, a variable of the service itself, stays a reference. One that
   leads to a vault or to nothing is left out and named.
9. **Everything else is said in the preview**, on the service it belongs to: Compose files kept in a
   repository, Bitbucket, Azure DevOps and uploaded sources, SSH keys, build arguments and secrets, build
   stages, mounted files, libSQL, domains for a path, redirects, basic auth, published ports, schedules,
   backups, Swarm settings. A field the reader does not know is not an error.
10. **What came over is checked as if typed.** Names, domains, images and settings go through the checks
    of the routes that add them by hand, and Compose files through the Compose import's.
11. **Until the other parts are in**, a Dokploy move shows the import, the check of the services and
    Finish. Copying and switching refuse it.

## Alternatives considered

- **A second importer beside Railway's:** nothing to take apart, and every later fix to creating,
  copying or switching would be made twice.
- **Dokploy's project export**, an encrypted file: no address to call and no key to keep, but its format
  is Dokploy's own, made for another Dokploy, and it cannot pause the apps later.
- **Reading Dokploy's database on its server:** part of it is encrypted, and its schema changes with
  every release.
- **Project and environment variables as shared ones:** one place to change them, but every app would
  receive all of them, and a `PORT` or `NODE_ENV` meant for one would change the others.
- **Same names in two environments as one service:** closer to how Servera works, but it is a guess, and
  a wrong one ties two unrelated services together.

## Consequences

- Dokploy at a public address needs HTTPS. One that is opened at `http://<ip>:3000` gets a domain first.
- The key can do what its owner can on Dokploy; the page asks for one made for the move.
- It is kept from the import on, though nothing uses it before the switch.
- The reader follows an API that Dokploy may change. It is written against v0.31, and the tests use a
  stand-in with answers of that shape (`scripts/testdata/fake-dokploy.py`); each part is also tried with
  a real Dokploy before it is merged.
