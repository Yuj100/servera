# Ghost on Servera

Publishing for blogs and newsletters, on MySQL 8.4.

- Category: Publishing
- License: MIT
- Website: https://ghost.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/ghost/compose.yaml

## What it creates

- Ghost: on its own domain (`ghost:6`)
- MySQL: managed database (`mysql:8.4`)

Generated for it: MYSQL_ROOT_PASSWORD.

## The first sign-in

Open /ghost right after deploying and create the owner account; whoever does it first owns the site.

## Start it

`servera add -t ghost`, or press + on a Servera dashboard and type Ghost.
