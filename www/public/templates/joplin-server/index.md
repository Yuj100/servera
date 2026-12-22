# Joplin Server on Servera

Sync server for the Joplin notes apps, with sharing and multiple users, on Postgres.

- Category: Productivity
- License: Joplin Server Personal Use License
- Website: https://joplinapp.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/joplin-server/compose.yaml

## What it creates

- Joplin Server: on its own domain (`joplin/server:3.7.6`)
- Postgres: managed database (`postgres:18`)

Generated for it: DEFAULT_ADMIN_PASSWORD, POSTGRES_PASSWORD.

## The first sign-in

admin@localhost with DEFAULT_ADMIN_PASSWORD; change the email in your profile after signing in. Sign-up stays off (SIGNUP_ENABLED); make accounts for people in its admin pages, and point the Joplin apps at this service's domain to sync.

## Start it

`servera add -t joplin-server`, or press + on a Servera dashboard and type Joplin Server.
