# AFFiNE on Servera

Docs, whiteboards and databases in one workspace, a Notion and Miro alternative, on Postgres with pgvector and Redis; needs about 1 GB of memory, and uploads live in a bucket on the control plane's disk.

- Category: Productivity
- License: MIT
- Website: https://affine.pro
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/affine/compose.yaml

## What it creates

- AFFiNE: on its own domain (`ghcr.io/toeverything/affine:0.27.4`)
- Files: bucket (`pgsty/silo:RELEASE.2026-12-16T00-00-00Z`)
- Postgres: managed database (`pgvector/pgvector:pg18`)
- Redis: managed database (`valkey/valkey:9`)

Generated for it: AFFINE_ADMIN_PASSWORD, MINIO_ROOT_PASSWORD, POSTGRES_PASSWORD.

## The first sign-in

admin@example.com (AFFINE_ADMIN_EMAIL) with AFFINE_ADMIN_PASSWORD, at / for the workspace and at /admin for the server's settings. While AFFiNE has no user, its setup page and setup call make whoever comes first the admin, so the container first runs AFFiNE on a port no domain reaches, makes this admin through that call, and only then serves; the setup page is never open. It does so on the first deploy only, so change the email and password in AFFiNE afterwards, not in the variables. Sign-up is off: invite people from a workspace once email is set up (the MAILER_* variables), or turn sign-up on in /admin → Settings → Authentication. Uploads live in the bucket: they go up through AFFiNE, and AFFiNE answers a download with a short-lived signed link to the bucket, so the installation's S3 endpoint must be reachable from people's browsers. AFFiNE's signing key and avatars stay on the volume. The server's search indexer is off, as in AFFiNE's own Compose file: it needs a Manticore or Elasticsearch server this template does not run. Creating it needs object storage on the installation.

## Start it

`servera add -t affine`, or press + on a Servera dashboard and type AFFiNE.
