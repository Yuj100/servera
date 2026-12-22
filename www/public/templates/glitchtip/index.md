# GlitchTip on Servera

Error tracking that works with Sentry's SDKs, with uptime monitoring, on Postgres and Redis.

- Category: Monitoring
- License: MIT
- Website: https://glitchtip.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/glitchtip/compose.yaml

## What it creates

- GlitchTip: on its own domain (`glitchtip/glitchtip:7`)
- Postgres: managed database (`postgres:18`)
- Redis: managed database (`valkey/valkey:9`)

Generated for it: GLITCHTIP_SECRET_KEY, POSTGRES_PASSWORD.

## The first sign-in

The first account to sign up is the admin; sign-up closes after it. Its emails go to its log until you set EMAIL_URL to an SMTP server.

## Start it

`servera add -t glitchtip`, or press + on a Servera dashboard and type GlitchTip.
