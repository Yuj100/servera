# WordPress on Servera

Websites and blogs with themes and plugins, on MySQL 8.4.

- Category: Publishing
- License: GPL-2.0
- Website: https://wordpress.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/wordpress/compose.yaml

## What it creates

- WordPress: on its own domain (`wordpress:7`)
- MySQL: managed database (`mysql:8.4`)

Generated for it: MYSQL_ROOT_PASSWORD.

## The first sign-in

The installer belongs to whoever opens the domain first: finish it right after deploying. WordPress, its themes and its plugins then update from its own dashboard, not through image updates.

## Start it

`servera add -t wordpress`, or press + on a Servera dashboard and type WordPress.
