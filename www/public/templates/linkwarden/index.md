# Linkwarden on Servera

Bookmark manager that keeps a copy of every page, with collections, tags and search, on Postgres and Meilisearch.

- Category: Productivity
- License: AGPL-3.0
- Website: https://linkwarden.app
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/linkwarden/compose.yaml

## What it creates

- Linkwarden: on its own domain (`ghcr.io/linkwarden/linkwarden:v2.17.0`)
- Postgres: managed database (`postgres:18`)
- Meilisearch: private (`getmeili/meilisearch:v1.13.3`)

Generated for it: MEILI_MASTER_KEY, NEXTAUTH_SECRET, POSTGRES_PASSWORD.

## The first sign-in

The first account made on its sign-up page is the admin. Make it right after deploying, then close sign-up with NEXT_PUBLIC_DISABLE_REGISTRATION=true.

## Start it

`servera add -t linkwarden`, or press + on a Servera dashboard and type Linkwarden.
