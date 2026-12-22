# NocoDB on Servera

Spreadsheet views, forms and an API over your tables, an Airtable alternative, on Postgres.

- Category: Developer tools
- License: Sustainable Use License
- Website: https://nocodb.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/nocodb/compose.yaml

## What it creates

- NocoDB: on its own domain (`nocodb/nocodb:2026.11.0`)
- Postgres: managed database (`postgres:18`)

Generated for it: NC_ADMIN_PASSWORD, NC_AUTH_JWT_SECRET, POSTGRES_PASSWORD.

## The first sign-in

admin@example.com with NC_ADMIN_PASSWORD. Then turn on invite-only sign-up under Account → App Settings: until then anyone can sign up, as a viewer who sees only what they are invited to.

## Start it

`servera add -t nocodb`, or press + on a Servera dashboard and type NocoDB.
