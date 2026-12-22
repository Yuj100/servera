# n8n on Servera

Workflow automation with 400+ integrations, on Postgres.

- Category: Automation
- License: Sustainable Use License
- Website: https://n8n.io
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/n8n/compose.yaml

## What it creates

- n8n: on its own domain (`n8nio/n8n:latest`)
- Postgres: managed database (`postgres:18`)

Generated for it: N8N_ENCRYPTION_KEY, POSTGRES_PASSWORD.

## The first sign-in

The first visit sets up the owner account: make it right after deploying.

## Start it

`servera add -t n8n`, or press + on a Servera dashboard and type n8n.
