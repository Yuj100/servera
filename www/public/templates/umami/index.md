# Umami on Servera

Privacy-friendly web analytics, a Google Analytics alternative, on Postgres.

- Category: Analytics
- License: MIT
- Website: https://umami.is
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/umami/compose.yaml

## What it creates

- Umami: on its own domain (`ghcr.io/umami-software/umami:3`)
- Postgres: managed database (`postgres:18`)

Generated for it: APP_SECRET, POSTGRES_PASSWORD, UMAMI_ADMIN_PASSWORD.

## The first sign-in

admin with UMAMI_ADMIN_PASSWORD, which replaces the umami every Umami starts with before it serves.

## Start it

`servera add -t umami`, or press + on a Servera dashboard and type Umami.
