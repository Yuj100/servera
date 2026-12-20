# Chatwoot on Servera

A shared inbox for website live chat, email and social messages, with a help center, on Postgres with pgvector and Redis; needs about 2 GB of memory, and files live in a bucket on the control plane's disk.

- Category: Communication
- License: MIT
- Website: https://www.chatwoot.com
- Template: https://github.com/servera-build/servera/tree/main/templates/chatwoot
- Deployed and checked on a test server every night.

## What it creates

- Chatwoot: on its own domain (`chatwoot/chatwoot:v4.21.0`)
- Sidekiq: private (`chatwoot/chatwoot:v4.21.0`)
- Files: bucket (`pgsty/silo:RELEASE.2026-12-16T00-00-00Z`)
- Postgres: private (`pgvector/pgvector:pg18`)
- Redis: managed database (`valkey/valkey:9`)

Generated for it: ACTIVE_RECORD_ENCRYPTION_DETERMINISTIC_KEY, ACTIVE_RECORD_ENCRYPTION_PRIMARY_KEY, ACTIVE_RECORD_ENCRYPTION_SALT_SECRET, CHATWOOT_ADMIN_PASSWORD, MINIO_ROOT_PASSWORD, POSTGRES_PASSWORD, SECRET_KEY_BASE.

## The first sign-in

admin@example.com (CHATWOOT_ADMIN_EMAIL) with CHATWOOT_ADMIN_PASSWORD, at / for the inbox and at /super_admin for the installation's settings. Chatwoot's onboarding page makes its first visitor the super admin, so the web service sets Chatwoot up before it serves (the first start loads the database for a minute or two) and the page is never open; the admin gets an account named Support (CHATWOOT_ACCOUNT_NAME). It does so on the first deploy only, so change the email and password in Chatwoot afterwards, not in the variables. Sign-up is off: invite agents from Settings → Agents once email is set up (MAILER_SENDER_EMAIL and the SMTP_* variables on both services). Attachments live in the bucket, so the installation's S3 endpoint must be reachable from people's browsers. Creating it needs object storage on the installation.

## Start it

On a Servera installation: New Project → Template → Chatwoot, or `servera add -t chatwoot`.
