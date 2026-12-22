# Phoenix on Servera

Tracing, evaluation and prompt management for LLM apps and agents, on OpenTelemetry and Postgres.

- Category: AI
- License: Elastic-2.0
- Website: https://phoenix.arize.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/phoenix/compose.yaml

## What it creates

- Phoenix: on its own domain (`arizephoenix/phoenix:version-23`)
- Postgres: managed database (`postgres:18`)

Generated for it: PHOENIX_DEFAULT_ADMIN_INITIAL_PASSWORD, PHOENIX_SECRET, POSTGRES_PASSWORD.

## The first sign-in

admin@localhost with PHOENIX_DEFAULT_ADMIN_INITIAL_PASSWORD, applied when Phoenix creates the admin on the first deploy only; Phoenix then asks you for a new password, so change it in Phoenix afterwards, not in the variables. Every page and every trace needs a sign-in or an API key, made under Settings. Apps send OTLP over HTTP to https://<domain>/v1/traces with the key as a bearer token; OTLP over gRPC (port 4317) is not published. Never change PHOENIX_SECRET after the first deploy: it signs sessions and encrypts the credentials Phoenix keeps.

## Start it

`servera add -t phoenix`, or press + on a Servera dashboard and type Phoenix.
