# Forgejo on Servera

Community-run Git hosting with pull requests, issues, packages and CI, on Postgres.

- Category: Developer tools
- License: GPL-3.0-or-later
- Website: https://forgejo.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/forgejo/compose.yaml

## What it creates

- Forgejo: on its own domain (`codeberg.org/forgejo/forgejo:17`)
- Postgres: managed database (`postgres:18`)

Generated for it: FORGEJO_INTERNAL_TOKEN, FORGEJO_SECRET_KEY, POSTGRES_PASSWORD.

## The first sign-in

The first account to register is the admin. Close sign-up afterwards with FORGEJO__service__DISABLE_REGISTRATION=true.

## Start it

`servera add -t forgejo`, or press + on a Servera dashboard and type Forgejo.
