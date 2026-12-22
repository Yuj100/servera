# Wiki.js on Servera

A wiki with a visual and a Markdown editor, versioned pages and search, on Postgres.

- Category: Content
- License: AGPL-3.0
- Website: https://js.wiki
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/wikijs/compose.yaml

## What it creates

- Wiki.js: on its own domain (`ghcr.io/requarks/wiki:2`)
- Postgres: managed database (`postgres:18`)

Generated for it: POSTGRES_PASSWORD.

## The first sign-in

No admin is made for you: open its domain right after deploying and finish the setup page with an admin email, a password and the site URL (https:// and the domain), then sign in. Whoever finishes it first becomes the admin.

## Start it

`servera add -t wikijs`, or press + on a Servera dashboard and type Wiki.js.
