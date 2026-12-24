# PhotoPrism on Servera

A photo library with search, faces and places for the photos you upload from the browser or over WebDAV, on MariaDB; needs about 3 GB of memory.

- Category: Media
- License: AGPL-3.0
- Website: https://www.photoprism.app
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/photoprism/compose.yaml

## What it creates

- PhotoPrism: on its own domain (`photoprism/photoprism:261223`)
- MariaDB: managed database (`mariadb:11.8`)

Generated for it: MYSQL_PASSWORD, MYSQL_ROOT_PASSWORD, PHOTOPRISM_ADMIN_PASSWORD.

## The first sign-in

admin (PHOTOPRISM_ADMIN_USER) with PHOTOPRISM_ADMIN_PASSWORD. They are read on the first start only, so change the password in PhotoPrism afterwards, not in the variables. Nobody can sign themselves up. Upload in the browser, or over WebDAV at https://<domain>/originals/ with the same user and password; what comes over WebDAV is indexed a few minutes later.

## Start it

`servera add -t photoprism`, or press + on a Servera dashboard and type PhotoPrism.
