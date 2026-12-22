# Shlink on Servera

A URL shortener with visit stats, custom slugs and a REST API, on Postgres.

- Category: Marketing
- License: MIT
- Website: https://shlink.io
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/shlink/compose.yaml

## What it creates

- Shlink: on its own domain (`shlinkio/shlink:5`)
- Postgres: managed database (`postgres:18`)

Generated for it: INITIAL_API_KEY, POSTGRES_PASSWORD.

## The first sign-in

No accounts: it is an API. Open app.getshlink.org (Shlink's web client, which runs in your browser), add a server with this service's URL and the API key, INITIAL_API_KEY in its Variables. Shlink saves the key on its first start only, so changing the variable later does not rotate it; make new keys with servera ssh -s Shlink -- shlink api-key:generate. Set GEOLITE_LICENSE_KEY (a free MaxMind key) to see where visits come from.

## Start it

`servera add -t shlink`, or press + on a Servera dashboard and type Shlink.
