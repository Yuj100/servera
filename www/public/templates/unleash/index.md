# Unleash on Servera

Feature flags with gradual rollouts, targeting and A/B tests, on Postgres.

- Category: Developer tools
- License: AGPL-3.0
- Website: https://www.getunleash.io
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/unleash/compose.yaml

## What it creates

- Unleash: on its own domain (`unleashorg/unleash-server:8`)
- Postgres: managed database (`postgres:18`)

Generated for it: ADMIN_PASSWORD, POSTGRES_PASSWORD.

## The first sign-in

admin with ADMIN_PASSWORD.

## Start it

`servera add -t unleash`, or press + on a Servera dashboard and type Unleash.
