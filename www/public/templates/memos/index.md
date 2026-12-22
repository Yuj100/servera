# Memos on Servera

A lightweight, self-hosted notes stream in Markdown, on Postgres.

- Category: Productivity
- License: MIT
- Website: https://usememos.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/memos/compose.yaml

## What it creates

- Memos: on its own domain (`neosmemo/memos:26.11.3`)
- Postgres: managed database (`postgres:18`)

Generated for it: POSTGRES_PASSWORD.

## The first sign-in

The first account made on the sign-up page is the admin. Others can sign up until you turn on "Disallow user registration" in Settings.

## Start it

`servera add -t memos`, or press + on a Servera dashboard and type Memos.
