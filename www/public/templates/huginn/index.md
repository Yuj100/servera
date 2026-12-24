# Huginn on Servera

Agents that watch websites, feeds and APIs and act on what they find, like an IFTTT of your own, on Postgres.

- Category: Automation
- License: MIT
- Website: https://github.com/huginn/huginn
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/huginn/compose.yaml

## What it creates

- Huginn: on its own domain (`ghcr.io/huginn/huginn:v2026.12.21`)
- Postgres: managed database (`postgres:18`)

Generated for it: HUGINN_ADMIN_PASSWORD, HUGINN_APP_SECRET, HUGINN_INVITATION_TOKEN, POSTGRES_PASSWORD.

## The first sign-in

admin (SEED_USERNAME) with SEED_PASSWORD. They are read on the first start only, so change the password in Huginn afterwards, not in the variables. To let someone else in, give them the generated INVITATION_CODE: the sign-up page asks for it. Huginn writes the code to its log when somebody signs up, and everyone who can see the project can read that, so set a new one afterwards and redeploy. Its agents can reach the project's private network, so invite only people you trust. For email, set the SMTP_* variables of [Huginn's example](https://github.com/huginn/huginn/blob/master/.env.example).

## Start it

`servera add -t huginn`, or press + on a Servera dashboard and type Huginn.
