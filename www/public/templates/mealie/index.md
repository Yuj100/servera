# Mealie on Servera

A recipe manager and meal planner with shopping lists, on Postgres.

- Category: Productivity
- License: AGPL-3.0
- Website: https://mealie.io
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/mealie/compose.yaml

## What it creates

- Mealie: on its own domain (`ghcr.io/mealie-recipes/mealie:v3.33.0`)
- Admin password: private (`ghcr.io/mealie-recipes/mealie:v3.33.0`)
- Postgres: managed database (`postgres:18`)

Generated for it: MEALIE_ADMIN_PASSWORD, POSTGRES_PASSWORD.

## The first sign-in

changeme@example.com with MEALIE_ADMIN_PASSWORD (the Admin password service's variables). Mealie makes its first admin with a published password and no variable changes it, so that one-shot service sets it as soon as Mealie answers; change the email in its settings. Sign-up stays off (ALLOW_SIGNUP); invite people from its settings.

## Start it

`servera add -t mealie`, or press + on a Servera dashboard and type Mealie.
