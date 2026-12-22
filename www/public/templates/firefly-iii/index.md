# Firefly III on Servera

A personal finance manager for budgets, accounts, bills and recurring transactions, on Postgres.

- Category: Finance
- License: AGPL-3.0-or-later
- Website: https://www.firefly-iii.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/firefly-iii/compose.yaml

## What it creates

- Firefly III: on its own domain (`fireflyiii/core:version-6`)
- Cron: private (`alpine:3`)
- Postgres: managed database (`postgres:18`)

Generated for it: FIREFLY_APP_KEY, POSTGRES_PASSWORD, STATIC_CRON_TOKEN.

## The first sign-in

The first account to register is the owner, and registration closes after it: register right after deploying. Its Cron service calls Firefly III's daily jobs (recurring transactions, auto-budgets, bill reminders) at 03:00.

## Start it

`servera add -t firefly-iii`, or press + on a Servera dashboard and type Firefly III.
