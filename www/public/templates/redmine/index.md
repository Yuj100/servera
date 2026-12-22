# Redmine on Servera

Project management with issue tracking, Gantt charts, time tracking, wikis and forums, on Postgres.

- Category: Developer tools
- License: GPL-2.0-or-later
- Website: https://www.redmine.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/redmine/compose.yaml

## What it creates

- Redmine: on its own domain (`redmine:7`)
- Postgres: managed database (`postgres:18`)

Generated for it: POSTGRES_PASSWORD, REDMINE_ADMIN_PASSWORD, REDMINE_SECRET_KEY.

## The first sign-in

admin with REDMINE_ADMIN_PASSWORD. Redmine makes admin with the published password admin and no variable changes it, so the first start replaces it before Redmine serves, and also loads Redmine's default trackers, statuses and roles (in REDMINE_LANG), sets the domain as its host name and turns self-registration off. This happens on the first deploy only, so change the password and email (REDMINE_ADMIN_EMAIL) in Redmine afterwards. Add people under Administration → Users, and set Administration → Settings → Authentication → Authentication required if projects should not be visible to anyone.

## Start it

`servera add -t redmine`, or press + on a Servera dashboard and type Redmine.
