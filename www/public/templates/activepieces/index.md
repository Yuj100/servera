# Activepieces on Servera

No-code automation with hundreds of integrations, AI agents and MCP, on Postgres and Redis.

- Category: Automation
- License: MIT
- Website: https://www.activepieces.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/activepieces/compose.yaml

## What it creates

- Activepieces: on its own domain (`ghcr.io/activepieces/activepieces:0.94.0-hotfix.1`)
- Postgres: managed database (`postgres:18`)
- Redis: managed database (`valkey/valkey:9`)

Generated for it: AP_ENCRYPTION_KEY, AP_JWT_SECRET, POSTGRES_PASSWORD.

## The first sign-in

The first account to sign up is the platform admin; after it, people join by invitation. On plain Postgres the Knowledge Base feature stays off, as it needs pgvector.

## Start it

`servera add -t activepieces`, or press + on a Servera dashboard and type Activepieces.
