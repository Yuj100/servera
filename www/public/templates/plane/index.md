# Plane on Servera

Project management for teams, with work items, cycles, modules, pages and views, on Postgres, Redis and RabbitMQ; files live in a bucket on the control plane's disk.

- Category: Productivity
- License: AGPL-3.0
- Website: https://plane.so
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/plane/compose.yaml

## What it creates

- Plane: on its own domain (`makeplane/plane-aio-community:v1.5.2`)
- RabbitMQ: private (`rabbitmq:4-alpine`)
- Files: bucket (`pgsty/silo:RELEASE.2026-12-16T00-00-00Z`)
- Postgres: managed database (`postgres:18`)
- Redis: managed database (`valkey/valkey:9`)

Generated for it: LIVE_SERVER_SECRET_KEY, MINIO_ROOT_PASSWORD, PLANE_ADMIN_PASSWORD, POSTGRES_PASSWORD, RABBITMQ_PASSWORD, SECRET_KEY.

## The first sign-in

admin@example.com (PLANE_ADMIN_EMAIL) with PLANE_ADMIN_PASSWORD, at /god-mode for the instance's settings and at / for the app, where it creates the first workspace. Plane's God mode makes its first visitor the instance admin, so the container sets Plane up before it serves (the first start migrates for a minute or two) and God mode is never open; it does so on the first deploy only, so change the email and password in Plane afterwards, not in the variables. Sign-up is off: invite people from a workspace once email is set up in God mode → Email, or turn sign-up on in God mode → Authentication. Uploads go from the browser straight to the bucket, so the installation's S3 endpoint must be reachable from people's browsers. Creating it needs object storage on the installation.

## Start it

`servera add -t plane`, or press + on a Servera dashboard and type Plane.
