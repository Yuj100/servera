# Snipe-IT on Servera

IT asset management for hardware, software licenses, accessories and consumables, and who has them, on MariaDB.

- Category: Productivity
- License: AGPL-3.0
- Website: https://snipeitapp.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/snipe-it/compose.yaml

## What it creates

- Snipe-IT: on its own domain (`snipe/snipe-it:v8.8.6`)
- MariaDB: managed database (`mariadb:11.8`)

Generated for it: MYSQL_PASSWORD, MYSQL_ROOT_PASSWORD, SNIPEIT_ADMIN_PASSWORD, SNIPEIT_APP_KEY.

## The first sign-in

admin (SNIPEIT_ADMIN_USER) with SNIPEIT_ADMIN_PASSWORD. Snipe-IT sends every page to a setup wizard that makes whoever finishes it the superuser, so the template does that setup itself before Snipe-IT serves on its domain, and the wizard is never open; a failed setup exits and is tried again on the next start. The variables are read on the first deploy only, so change the email and password in your account afterwards. There is no sign-up: add people under People. Set the MAIL_* variables to an SMTP server for password resets and alerts.

## Start it

`servera add -t snipe-it`, or press + on a Servera dashboard and type Snipe-IT.
