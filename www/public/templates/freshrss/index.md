# FreshRSS on Servera

Self-hosted RSS and Atom feed aggregator with API access and extensions, on Postgres.

- Category: Content
- License: AGPL-3.0
- Website: https://freshrss.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/freshrss/compose.yaml

## What it creates

- FreshRSS: on its own domain (`freshrss/freshrss:1`)
- Postgres: managed database (`postgres:18`)

Generated for it: ADMIN_PASSWORD, POSTGRES_PASSWORD.

## The first sign-in

admin with ADMIN_PASSWORD (also set as the initial API password).

## Start it

`servera add -t freshrss`, or press + on a Servera dashboard and type FreshRSS.
