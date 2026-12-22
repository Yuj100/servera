# Twenty on Servera

Open-source CRM with a modern interface, custom objects and fields, workflows and an API, on Postgres and Redis; needs about 2.5 GB of memory, and files live in a bucket on the control plane's disk.

- Category: Productivity
- License: AGPL-3.0
- Website: https://twenty.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/twenty/compose.yaml

## What it creates

- Twenty: on its own domain (`twentycrm/twenty:v2.74`)
- Worker: private (`twentycrm/twenty:v2.74`)
- Files: bucket (`pgsty/silo:RELEASE.2026-12-16T00-00-00Z`)
- Postgres: managed database (`postgres:18`)
- Redis: managed database (`valkey/valkey:9`)

Generated for it: APP_SECRET, ENCRYPTION_KEY, MINIO_ROOT_PASSWORD, POSTGRES_PASSWORD, TWENTY_ADMIN_PASSWORD.

## The first sign-in

admin@example.com (TWENTY_ADMIN_EMAIL) with TWENTY_ADMIN_PASSWORD, in the workspace Twenty (TWENTY_WORKSPACE_NAME), as its server admin. Twenty's first sign-up becomes the server admin and creates the workspace, so the server signs this account up itself before it serves, on a port no domain reaches (the first start migrates for a minute). Creating the workspace writes files to the bucket, so until the bucket can be reached the domain shows only a notice saying Twenty is not set up yet, and the setup tries again every 30 seconds (the service's logs say why it failed). The setup runs on the first deploy only, so change the email and password in Twenty afterwards, not in the variables. Sign-up is closed once the workspace exists: invite people from Settings → Members once email is set up (EMAIL_DRIVER and the EMAIL_SMTP_* variables on both services). The workspace's invite link, which lets anyone who has it join, starts off: turn it on in Settings → Members if you want it. Files go through the server to the bucket, so the bucket's endpoint does not have to be reachable from browsers. It needs about 2.5 GB of memory. Creating it needs object storage on the installation.

## Start it

`servera add -t twenty`, or press + on a Servera dashboard and type Twenty.
