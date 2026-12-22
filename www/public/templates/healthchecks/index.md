# Healthchecks on Servera

Cron job and background task monitoring that alerts you when a ping is late, on Postgres.

- Category: Monitoring
- License: BSD-3-Clause
- Website: https://healthchecks.io
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/healthchecks/compose.yaml

## What it creates

- Healthchecks: on its own domain (`healthchecks/healthchecks:v5.0.3`)
- Postgres: managed database (`postgres:18`)

Generated for it: HC_ADMIN_PASSWORD, HC_SECRET_KEY, POSTGRES_PASSWORD.

## The first sign-in

admin@example.com with HC_ADMIN_PASSWORD. Sign-up is closed, as it needs an email server; set EMAIL_HOST and the other EMAIL_* variables for email alerts.

## Start it

`servera add -t healthchecks`, or press + on a Servera dashboard and type Healthchecks.
