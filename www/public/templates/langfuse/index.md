# Langfuse on Servera

LLM observability for the AI apps you run, with traces, evaluations, prompt management and costs, on ClickHouse, Postgres and Redis; wants 16 GB of memory, and its files live in a bucket on the control plane's disk.

- Category: AI
- License: MIT
- Website: https://langfuse.com
- Template: https://github.com/servera-build/servera/tree/main/templates/langfuse
- Deployed and checked on a test server every night.

## What it creates

- Langfuse: on its own domain (`docker.langfuse.com/langfuse/langfuse:4`)
- Worker: private (`docker.langfuse.com/langfuse/langfuse-worker:4`)
- ClickHouse: private (`clickhouse/clickhouse-server:26.3.62.3`)
- Files: bucket (`pgsty/silo:RELEASE.2026-12-16T00-00-00Z`)
- Postgres: managed database (`postgres:18`)
- Redis: managed database (`valkey/valkey:9`)

Generated for it: CLICKHOUSE_PASSWORD, LANGFUSE_ENCRYPTION_SECRET, LANGFUSE_INIT_USER_PASSWORD, LANGFUSE_PUBLIC_KEY, LANGFUSE_SALT_SECRET, LANGFUSE_SECRET_KEY, MINIO_ROOT_PASSWORD, NEXTAUTH_SECRET, POSTGRES_PASSWORD.

## The first sign-in

admin@example.com (LANGFUSE_INIT_USER_EMAIL) with LANGFUSE_INIT_USER_PASSWORD, as owner of the organisation and its first project. Langfuse creates them itself at each start (the first start migrates for a minute or two) and changes nothing that exists, so change the password in Langfuse afterwards, not in the variables. Sign-up is off: invite people from the organisation's settings. The project's API keys are the Langfuse service's LANGFUSE_INIT_PROJECT_PUBLIC_KEY and LANGFUSE_INIT_PROJECT_SECRET_KEY variables; give them to your apps' SDKs with LANGFUSE_BASE_URL set to the domain. Media goes from the browser straight to the bucket, so the installation's S3 endpoint must be reachable from people's browsers. Creating it needs object storage on the installation; it wants 16 GB of memory.

## Start it

On a Servera installation: New Project → Template → Langfuse, or `servera add -t langfuse`.
