# Docmost on Servera

Collaborative wiki and documentation, with spaces, pages and permissions, on Postgres and Redis.

- Category: Productivity
- License: AGPL-3.0
- Website: https://docmost.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/docmost/compose.yaml

## What it creates

- Docmost: on its own domain (`docmost/docmost:0.98.1`)
- Postgres: managed database (`postgres:18`)
- Redis: managed database (`valkey/valkey:9`)

Generated for it: APP_SECRET, POSTGRES_PASSWORD.

## The first sign-in

The first visit creates the workspace and its owner: open its domain right after deploying and make your account; anyone who gets there first becomes the owner.

## Start it

`servera add -t docmost`, or press + on a Servera dashboard and type Docmost.
