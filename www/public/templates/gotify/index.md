# Gotify on Servera

A simple server for sending and receiving push messages in real time.

- Category: Communication
- License: MIT
- Website: https://gotify.net
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/gotify/compose.yaml

## What it creates

- Gotify: on its own domain (`gotify/server:3`)

Generated for it: GOTIFY_DEFAULTUSER_PASS.

## The first sign-in

admin with GOTIFY_DEFAULTUSER_PASS.

## Start it

`servera add -t gotify`, or press + on a Servera dashboard and type Gotify.
