# Kanboard on Servera

A simple Kanban board for projects and tasks, with swimlanes, subtasks and automatic actions, on Postgres.

- Category: Productivity
- License: MIT
- Website: https://kanboard.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/kanboard/compose.yaml

## What it creates

- Kanboard: on its own domain (`kanboard/kanboard:v1.2.59`)
- Postgres: managed database (`postgres:18`)

Generated for it: KANBOARD_ADMIN_PASSWORD, POSTGRES_PASSWORD.

## The first sign-in

admin with KANBOARD_ADMIN_PASSWORD. Kanboard makes its first admin with the published password admin and no variable changes it, so the template replaces it before Kanboard first serves; it does so only while that password is still admin, so change it in Kanboard afterwards, not in the variables. Change the admin's email in its profile, and add people under Users. The web plugin installer stays off (PLUGIN_INSTALLER).

## Start it

`servera add -t kanboard`, or press + on a Servera dashboard and type Kanboard.
