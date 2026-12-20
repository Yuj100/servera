# Penpot on Servera

Open-source design and prototyping for teams, a Figma alternative, on Postgres and Valkey; needs about 3-4 GB of memory (a JVM backend and a Chromium exporter), and files live in a bucket on the control plane's disk.

- Category: Design
- License: MPL-2.0
- Website: https://penpot.app
- Template: https://github.com/servera-build/servera/tree/main/templates/penpot
- Deployed and checked on a test server every night.

## What it creates

- Penpot: on its own domain (`penpotapp/frontend:2.20`)
- Backend: private (`penpotapp/backend:2.20`)
- Exporter: private (`penpotapp/exporter:2.20`)
- Files: bucket (`pgsty/silo:RELEASE.2026-12-16T00-00-00Z`)
- Postgres: managed database (`postgres:18`)
- Valkey: managed database (`valkey/valkey:9`)

Generated for it: MINIO_ROOT_PASSWORD, PENPOT_ADMIN_PASSWORD, PENPOT_EXPORTER_SHARED_KEY, PENPOT_SECRET_KEY, POSTGRES_PASSWORD.

## The first sign-in

admin@example.com (PENPOT_ADMIN_EMAIL) with PENPOT_ADMIN_PASSWORD. Anyone could register on a stock Penpot, so registration is off and the backend makes this profile itself once it is up (the first start migrates for a minute or two); it does so on the first deploy only, so change the email and password in Penpot afterwards, not in the variables. Only people invited to a team can sign up, and invitations go by email: set PENPOT_SMTP_HOST, PENPOT_SMTP_PORT, PENPOT_SMTP_USERNAME, PENPOT_SMTP_PASSWORD, PENPOT_SMTP_TLS and PENPOT_SMTP_DEFAULT_FROM on the Backend, add enable-smtp to PENPOT_FLAGS, and redeploy. Only the frontend has a domain: the Backend and the Exporter read Penpot's address from it when they start, so after changing the frontend's domain, redeploy them too. It needs about 3-4 GB of memory. Creating it needs object storage on the installation.

## Start it

On a Servera installation: New Project → Template → Penpot, or `servera add -t penpot`.
