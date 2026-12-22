# LiteLLM on Servera

One OpenAI-compatible gateway to 100+ LLM providers, with virtual keys, budgets, spend tracking and an admin UI, on Postgres.

- Category: AI
- License: MIT
- Website: https://www.litellm.ai
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/litellm/compose.yaml

## What it creates

- LiteLLM: on its own domain (`ghcr.io/berriai/litellm:v1.114.1`)
- Postgres: managed database (`postgres:18`)

Generated for it: LITELLM_MASTER_KEY, LITELLM_SALT_KEY, POSTGRES_PASSWORD, UI_PASSWORD.

## The first sign-in

The admin UI at /ui: admin (UI_USERNAME) with UI_PASSWORD, read at each start, so change the variable and redeploy. The API takes the master key, the whole value of the LiteLLM service's LITELLM_MASTER_KEY variable (sk- and 32 characters), as a bearer token; make virtual keys for your apps with it rather than handing it out. Add models and their providers' keys in the UI; they are kept in Postgres, so no config file is needed. Never change LITELLM_SALT_KEY after the first deploy: it encrypts the providers' keys stored in Postgres.

## Start it

`servera add -t litellm`, or press + on a Servera dashboard and type LiteLLM.
