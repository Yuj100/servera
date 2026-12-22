# Immich on Servera

Photo and video library with backup from your phone, albums, sharing, faces, places and smart search, on Postgres with pgvector and Redis; needs about 6 GB of memory.

- Category: Media
- License: AGPL-3.0
- Website: https://immich.app
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/immich/compose.yaml

## What it creates

- Immich: on its own domain (`ghcr.io/immich-app/immich-server:v4`)
- Machine learning: private (`ghcr.io/immich-app/immich-machine-learning:v4`)
- Postgres: managed database (`pgvector/pgvector:pg18`)
- Redis: managed database (`valkey/valkey:9`)

Generated for it: IMMICH_ADMIN_PASSWORD, POSTGRES_PASSWORD, REDIS_PASSWORD.

## The first sign-in

admin@example.com (IMMICH_ADMIN_EMAIL) with IMMICH_ADMIN_PASSWORD. Immich's sign-up page makes its first visitor the admin, so the container makes the admin itself before Immich serves, through Immich's own sign-up call on a port no domain reaches (the first start migrates for a few minutes), and Immich then serves with that call closed. It changes nothing once there is an admin, so change the password in Immich, not in the variables. Nobody can sign themselves up: add people under Administration → Users. The mobile apps sign in with the service's domain as the server URL. It needs about 6 GB of memory; machine learning downloads its models the first time faces or smart search run.

## Start it

`servera add -t immich`, or press + on a Servera dashboard and type Immich.
