# Langflow on Servera

Build AI agents, RAG pipelines and MCP servers visually, and serve them as an API, on Postgres.

- Category: AI
- License: MIT
- Website: https://www.langflow.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/langflow/compose.yaml

## What it creates

- Langflow: on its own domain (`langflowai/langflow:1.14.1`)
- Postgres: managed database (`postgres:18`)

Generated for it: LANGFLOW_SECRET_KEY, LANGFLOW_SUPERUSER_PASSWORD, POSTGRES_PASSWORD.

## The first sign-in

admin (LANGFLOW_SUPERUSER) with LANGFLOW_SUPERUSER_PASSWORD. Langflow creates its superuser on the first start only, so change the password in Langflow afterwards, not in the variables. Public sign-up, which Langflow leaves open by default, is off: add accounts from the Admin Page. Running a flow through the API needs a Langflow API key, made in Settings. Never change LANGFLOW_SECRET_KEY after the first deploy: it encrypts the API keys saved in flows and global variables.

## Start it

`servera add -t langflow`, or press + on a Servera dashboard and type Langflow.
