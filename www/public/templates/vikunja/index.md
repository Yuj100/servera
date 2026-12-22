# Vikunja on Servera

Tasks and projects as lists, boards, Gantt charts and tables, on Postgres.

- Category: Productivity
- License: AGPL-3.0
- Website: https://vikunja.io
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/vikunja/compose.yaml

## What it creates

- Vikunja: on its own domain (`vikunja/vikunja:2.8.0`)
- Postgres: managed database (`postgres:18`)

Generated for it: POSTGRES_PASSWORD, VIKUNJA_SERVICE_SECRET.

## The first sign-in

Starts closed: no sign-up page. Make your account in a shell: servera ssh -s Vikunja, then ./vikunja user create -u you -e you@example.com (it asks for the password) and ./vikunja user set-admin --admin you; add other people the same way, or set VIKUNJA_SERVICE_ENABLEREGISTRATION to true to let them sign up.

## Start it

`servera add -t vikunja`, or press + on a Servera dashboard and type Vikunja.
