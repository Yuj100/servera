# Nextcloud on Servera

Files, calendars, contacts and office documents in your own cloud, on Postgres and Redis.

- Category: Productivity
- License: AGPL-3.0
- Website: https://nextcloud.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/nextcloud/compose.yaml

## What it creates

- Nextcloud: on its own domain (`nextcloud:35-apache`)
- Postgres: managed database (`postgres:18`)
- Redis: managed database (`valkey/valkey:9`)

Generated for it: NEXTCLOUD_ADMIN_PASSWORD, POSTGRES_PASSWORD, REDIS_PASSWORD.

## The first sign-in

admin with NEXTCLOUD_ADMIN_PASSWORD. The first start installs it, which takes a minute or two.

## Start it

`servera add -t nextcloud`, or press + on a Servera dashboard and type Nextcloud.
