# LibreChat on Servera

A ChatGPT-style chat for OpenAI, Anthropic, Google and many more providers at once, with agents, file chat, search and multi-user accounts, on MongoDB and Meilisearch; files live in a bucket on the control plane's disk. Plan on about 1 GB of memory.

- Category: AI
- License: MIT
- Website: https://www.librechat.ai
- Template: https://github.com/servera-build/servera/tree/main/templates/librechat
- Deployed and checked on a test server every night.

## What it creates

- LibreChat: on its own domain (`registry.librechat.ai/librechat-ai/librechat:v0.8.9`)
- Meilisearch: private (`getmeili/meilisearch:v1.60.1`)
- Files: bucket (`pgsty/silo:RELEASE.2026-12-16T00-00-00Z`)
- MongoDB: managed database (`mongo:8`)

Generated for it: CREDS_IV_SECRET, CREDS_KEY, JWT_REFRESH_SECRET, JWT_SECRET, LIBRECHAT_ADMIN_PASSWORD, MEILI_MASTER_KEY, MINIO_ROOT_PASSWORD, MONGO_INITDB_ROOT_PASSWORD.

## The first sign-in

admin@example.com (LIBRECHAT_ADMIN_EMAIL) with LIBRECHAT_ADMIN_PASSWORD. Sign-up is off, so no one else can make an account: the container makes this one, LibreChat's admin, with LibreChat's own create-user script before it serves, on the first deploy only, so change the password in LibreChat afterwards, not in the variables. Add people in the service's shell (servera ssh -s LibreChat, then cd /app && npm run create-user), or turn sign-up on for a while with ALLOW_REGISTRATION=true. OpenAI, Anthropic and Google start with each person entering their own key in the model picker; for one key for everyone, put it in OPENAI_API_KEY, ANTHROPIC_API_KEY or GOOGLE_KEY instead of user_provided. Never change CREDS_KEY or CREDS_IV_SECRET after the first deploy: they encrypt the keys people save. Images load from the bucket with signed URLs, so the installation's S3 endpoint must be reachable from people's browsers. Creating it needs object storage on the installation.

## Start it

On a Servera installation: New Project → Template → LibreChat, or `servera add -t librechat`.
