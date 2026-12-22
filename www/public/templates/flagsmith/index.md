# Flagsmith on Servera

Feature flags and remote config for web, mobile and server apps, on Postgres.

- Category: Developer tools
- License: BSD-3-Clause
- Website: https://www.flagsmith.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/flagsmith/compose.yaml

## What it creates

- Flagsmith: on its own domain (`flagsmith/flagsmith:2.299`)
- Postgres: managed database (`postgres:18`)

Generated for it: DJANGO_SECRET_KEY, POSTGRES_PASSWORD.

## The first sign-in

The first person to sign up becomes the organization's administrator: sign up right after deploying.

## Start it

`servera add -t flagsmith`, or press + on a Servera dashboard and type Flagsmith.
