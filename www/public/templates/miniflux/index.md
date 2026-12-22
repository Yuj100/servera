# Miniflux on Servera

A minimalist feed reader for RSS, Atom and JSON Feed, on Postgres.

- Category: Content
- License: Apache-2.0
- Website: https://miniflux.app
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/miniflux/compose.yaml

## What it creates

- Miniflux: on its own domain (`miniflux/miniflux:2.3.6`)
- Postgres: managed database (`postgres:18`)

Generated for it: ADMIN_PASSWORD, POSTGRES_PASSWORD.

## The first sign-in

admin with ADMIN_PASSWORD.

## Start it

`servera add -t miniflux`, or press + on a Servera dashboard and type Miniflux.
