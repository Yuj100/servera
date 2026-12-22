# Infisical on Servera

Secrets management for teams and their apps, with environments, versioning, rotation and machine identities, on Postgres and Redis.

- Category: Security
- License: MIT
- Website: https://infisical.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/infisical/compose.yaml

## What it creates

- Infisical: on its own domain (`infisical/infisical:v0.167.26`)
- Postgres: managed database (`postgres:18`)
- Redis: managed database (`valkey/valkey:9`)

Generated for it: AUTH_SECRET, ENCRYPTION_KEY, INFISICAL_ADMIN_PASSWORD, INSTANCE_SETUP_TOKEN, POSTGRES_PASSWORD.

## The first sign-in

admin@example.com (INFISICAL_ADMIN_EMAIL) with INFISICAL_ADMIN_PASSWORD. Infisical's first account becomes its super admin, so the setup page asks for the generated INSTANCE_SETUP_TOKEN, and the template sets Infisical up itself as soon as it answers (the first start takes a minute or two); sign-up closes after it, so invite people to the organization, which needs an SMTP server (SMTP_HOST and the other SMTP_* variables). It does so on the first deploy only, so change the email and password in Infisical afterwards, not in the variables. Never change ENCRYPTION_KEY after the first deploy: every stored secret is encrypted with it, and Infisical does not start with another one (the template hands Infisical these 32 characters in base64, the form its docs ask for).

## Start it

`servera add -t infisical`, or press + on a Servera dashboard and type Infisical.
