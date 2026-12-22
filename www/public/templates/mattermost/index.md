# Mattermost on Servera

Team chat with channels, threads, calls and integrations, on Postgres.

- Category: Communication
- License: MIT
- Website: https://mattermost.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/mattermost/compose.yaml

## What it creates

- Mattermost: on its own domain (`mattermost/mattermost-team-edition:12.2.0`)
- Postgres: managed database (`postgres:18`)

Generated for it: POSTGRES_PASSWORD.

## The first sign-in

The first account created is the system admin; after it, people join by invitation. Its image is for x86-64 servers only.

## Start it

`servera add -t mattermost`, or press + on a Servera dashboard and type Mattermost.
