# Planka on Servera

Kanban boards for projects and teams, with real-time updates, attachments and notifications, on Postgres.

- Category: Productivity
- License: PLANKA Fair Use License
- Website: https://planka.app
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/planka/compose.yaml

## What it creates

- Planka: on its own domain (`ghcr.io/plankanban/planka:2.3.1`)
- Postgres: managed database (`postgres:18`)

Generated for it: DEFAULT_ADMIN_PASSWORD, PLANKA_SECRET_KEY, POSTGRES_PASSWORD.

## The first sign-in

admin or admin@example.com (DEFAULT_ADMIN_USERNAME, DEFAULT_ADMIN_EMAIL) with DEFAULT_ADMIN_PASSWORD. Planka has no sign-up page; make accounts for people in its admin settings. It applies these variables on every start, so the password is the variable: change it there and redeploy. While DEFAULT_ADMIN_EMAIL is set, that account cannot be edited or deleted in Planka. Its license allows personal and internal use, not a paid service for others.

## Start it

`servera add -t planka`, or press + on a Servera dashboard and type Planka.
