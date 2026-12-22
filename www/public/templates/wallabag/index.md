# Wallabag on Servera

Read-it-later app that saves web pages to read without clutter, on Postgres.

- Category: Content
- License: MIT
- Website: https://wallabag.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/wallabag/compose.yaml

## What it creates

- Wallabag: on its own domain (`wallabag/wallabag:2`)
- Postgres: managed database (`postgres:18`)

Generated for it: POSTGRES_PASSWORD, WALLABAG_ADMIN_PASSWORD, WALLABAG_SECRET.

## The first sign-in

wallabag with WALLABAG_ADMIN_PASSWORD. The first start installs it and replaces its published default password before serving, which takes a minute or two. Sign-up is off; add people from its admin menu, and set SYMFONY__ENV__MAILER_DSN to an SMTP server for email.

## Start it

`servera add -t wallabag`, or press + on a Servera dashboard and type Wallabag.
