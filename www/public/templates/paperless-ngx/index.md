# Paperless-ngx on Servera

Scan, OCR, tag and search your paper documents, on Postgres and Redis.

- Category: Productivity
- License: GPL-3.0
- Website: https://docs.paperless-ngx.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/paperless-ngx/compose.yaml

## What it creates

- Paperless-ngx: on its own domain (`ghcr.io/paperless-ngx/paperless-ngx:3.6`)
- Postgres: managed database (`postgres:18`)
- Redis: managed database (`valkey/valkey:9`)

Generated for it: PAPERLESS_ADMIN_PASSWORD, PAPERLESS_SECRET_KEY, POSTGRES_PASSWORD.

## The first sign-in

admin with PAPERLESS_ADMIN_PASSWORD. Upload documents in the browser or by mail.

## Start it

`servera add -t paperless-ngx`, or press + on a Servera dashboard and type Paperless-ngx.
