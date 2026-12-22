# Matomo on Servera

Web analytics on your own server, with goals and ecommerce, and funnels or heatmaps through plugins, on MariaDB.

- Category: Analytics
- License: GPL-3.0-or-later
- Website: https://matomo.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/matomo/compose.yaml

## What it creates

- Matomo: on its own domain (`matomo:6-apache`)
- MariaDB: managed database (`mariadb:11.8`)

Generated for it: MATOMO_ADMIN_PASSWORD, MYSQL_ROOT_PASSWORD.

## The first sign-in

admin (MATOMO_ADMIN_USER) with MATOMO_ADMIN_PASSWORD. Matomo installs from a web wizard that anyone could finish first, so the template fills it in itself before Matomo answers on its domain, and the wizard is never open. The install also makes a first website, "My website" for https://example.com (MATOMO_SITE_NAME, MATOMO_SITE_URL): change it under Administration → Websites → Manage and copy its tracking code from there. These variables are read on the first deploy only, so change the password and email in Matomo afterwards. Before moving it to a domain of your own, add that domain under Administration → System → General settings → Trusted Matomo hostname, or Matomo refuses the sign-in there. Its files live on the volume, so Matomo updates from its own dashboard, not through image updates.

## Start it

`servera add -t matomo`, or press + on a Servera dashboard and type Matomo.
