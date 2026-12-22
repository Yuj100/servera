# Grafana on Servera

Dashboards and alerts for your metrics, logs and traces, with its data in SQLite.

- Category: Monitoring
- License: AGPL-3.0
- Website: https://grafana.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/grafana/compose.yaml

## What it creates

- Grafana: on its own domain (`grafana/grafana:13.4`)

Generated for it: GF_SECURITY_ADMIN_PASSWORD.

## The first sign-in

admin with GF_SECURITY_ADMIN_PASSWORD. Change it after signing in.

## Start it

`servera add -t grafana`, or press + on a Servera dashboard and type Grafana.
