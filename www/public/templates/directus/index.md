# Directus on Servera

A headless CMS and data studio over Postgres, with a REST and GraphQL API.

- Category: Content
- License: BSL-1.1
- Website: https://directus.io
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/directus/compose.yaml

## What it creates

- Directus: on its own domain (`directus/directus:11`)
- Postgres: managed database (`postgres:18`)

Generated for it: ADMIN_PASSWORD, DIRECTUS_SECRET, POSTGRES_PASSWORD.

## The first sign-in

admin@example.com with ADMIN_PASSWORD; change both after signing in.

## Start it

`servera add -t directus`, or press + on a Servera dashboard and type Directus.
