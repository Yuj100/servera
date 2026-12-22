# Vaultwarden on Servera

A password manager that works with the Bitwarden apps, on Postgres.

- Category: Security
- License: AGPL-3.0
- Website: https://github.com/dani-garcia/vaultwarden
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/vaultwarden/compose.yaml

## What it creates

- Vaultwarden: on its own domain (`vaultwarden/server:1.37.5`)
- Postgres: managed database (`postgres:18`)

Generated for it: ADMIN_TOKEN, POSTGRES_PASSWORD.

## The first sign-in

Sign-up starts closed: open /admin with ADMIN_TOKEN and invite yourself.

## Start it

`servera add -t vaultwarden`, or press + on a Servera dashboard and type Vaultwarden.
