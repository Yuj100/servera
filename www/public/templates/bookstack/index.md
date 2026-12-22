# BookStack on Servera

Documentation organised as shelves, books and pages, on MariaDB.

- Category: Content
- License: MIT
- Website: https://www.bookstackapp.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/bookstack/compose.yaml

## What it creates

- BookStack: on its own domain (`lscr.io/linuxserver/bookstack:v26.12-ls304`)
- Admin setup: private (`lscr.io/linuxserver/bookstack:v26.12-ls304`)
- MariaDB: managed database (`mariadb:11.8`)

Generated for it: BOOKSTACK_ADMIN_PASSWORD, BOOKSTACK_APP_KEY, MYSQL_ROOT_PASSWORD.

## The first sign-in

admin@example.com (BOOKSTACK_ADMIN_EMAIL) with BOOKSTACK_ADMIN_PASSWORD. BookStack starts with the published admin@admin.com / password; its Admin setup service replaces that admin with these as soon as BookStack has set up its database, then exits. It does so on the first deploy only, so change the email and password in BookStack afterwards, not in the variables.

## Start it

`servera add -t bookstack`, or press + on a Servera dashboard and type BookStack.
