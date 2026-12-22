# Pocket ID on Servera

Lightweight, passkey-only OpenID Connect provider for single sign-on, on Postgres.

- Category: Security
- License: BSD-2-Clause
- Website: https://pocket-id.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/pocket-id/compose.yaml

## What it creates

- Pocket ID: on its own domain (`ghcr.io/pocket-id/pocket-id:v3`)
- Postgres: managed database (`postgres:18`)

Generated for it: ENCRYPTION_KEY, POSTGRES_PASSWORD.

## The first sign-in

The first person to open the domain creates the admin passkey on the setup page, which closes once claimed: finish it right after deploying. If the only admin is locked out, run servera ssh -s "Pocket ID" -- /app/pocket-id one-time-access-token <user> for a one-time sign-in link.

## Start it

`servera add -t pocket-id`, or press + on a Servera dashboard and type Pocket ID.
