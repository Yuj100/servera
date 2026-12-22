# Baserow on Servera

A no-code database and Airtable alternative, with an app builder and automations, on Postgres and Redis.

- Category: Productivity
- License: MIT
- Website: https://baserow.io
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/baserow/compose.yaml

## What it creates

- Baserow: on its own domain (`baserow/baserow:3.0.1`)
- Postgres: managed database (`postgres:18`)
- Redis: managed database (`valkey/valkey:9`)

Generated for it: BASEROW_ADMIN_PASSWORD, BASEROW_JWT_SIGNING_KEY, POSTGRES_PASSWORD, REDIS_PASSWORD, SECRET_KEY.

## The first sign-in

admin@example.com (BASEROW_ADMIN_EMAIL) with BASEROW_ADMIN_PASSWORD. Baserow's first account becomes its instance admin, so the template signs that one up as soon as Baserow answers (the first start takes a few minutes), then turns off sign-up; invite people to a workspace, or turn sign-up back on in Admin → Settings. It does so only while Baserow has no account, so change the email and password in Baserow afterwards, not in the variables. If its log says someone else signed up first, remove these services and deploy the template again.

## Start it

`servera add -t baserow`, or press + on a Servera dashboard and type Baserow.
