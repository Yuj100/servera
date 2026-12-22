# HedgeDoc on Servera

Collaborative Markdown notes, edited together in real time, on Postgres.

- Category: Productivity
- License: AGPL-3.0
- Website: https://hedgedoc.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/hedgedoc/compose.yaml

## What it creates

- HedgeDoc: on its own domain (`quay.io/hedgedoc/hedgedoc:1.12.3`)
- Postgres: managed database (`postgres:18`)

Generated for it: CMD_SESSION_SECRET, POSTGRES_PASSWORD.

## The first sign-in

Starts closed: no anonymous notes and no sign-up page. Make your account in a shell: servera ssh -s HedgeDoc, then ./bin/manage_users --add you@example.com (it asks for the password); add other people the same way, or set CMD_ALLOW_EMAIL_REGISTER to true to let them sign up.

## Start it

`servera add -t hedgedoc`, or press + on a Servera dashboard and type HedgeDoc.
