# Gitea on Servera

Git hosting with pull requests, issues and CI, on Postgres.

- Category: Developer tools
- License: MIT
- Website: https://about.gitea.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/gitea/compose.yaml

## What it creates

- Gitea: on its own domain (`gitea/gitea:1`)
- Postgres: managed database (`postgres:18`)

Generated for it: GITEA_ADMIN_PASSWORD, GITEA_INTERNAL_TOKEN, GITEA_SECRET_KEY, POSTGRES_PASSWORD.

## The first sign-in

gitadmin with GITEA_ADMIN_PASSWORD. The installer is locked and sign-up is closed: add people in Site Administration → User Accounts.

## Start it

`servera add -t gitea`, or press + on a Servera dashboard and type Gitea.
