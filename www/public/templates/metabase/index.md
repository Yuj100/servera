# Metabase on Servera

Business intelligence: dashboards and questions over your databases.

- Category: Analytics
- License: AGPL-3.0
- Website: https://www.metabase.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/metabase/compose.yaml

## What it creates

- Metabase: on its own domain (`metabase/metabase:latest`)
- Postgres: managed database (`postgres:18`)

Generated for it: POSTGRES_PASSWORD.

## The first sign-in

Its setup page makes the first visitor the admin: finish it right after deploying.

## Start it

`servera add -t metabase`, or press + on a Servera dashboard and type Metabase.
