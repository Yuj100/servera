# Cap on Servera

A privacy-friendly CAPTCHA for your sites that checks visitors with a proof of work instead of pictures, with a dashboard for site keys, traffic and rules.

- Category: Security
- License: Apache-2.0
- Website: https://trycap.dev
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/cap/compose.yaml

## What it creates

- Cap: on its own domain (`tiago2/cap:4`)
- Valkey: managed database (`valkey/valkey:9`)

Generated for it: ADMIN_KEY.

## The first sign-in

The generated ADMIN_KEY, on the sign-in page. Create a site key there; its settings show the snippet for your page and the secret your backend checks tokens with. Cap encrypts the secrets it stores with ADMIN_KEY, so to change it, set the new one and put the old one in ADMIN_KEY_PREVIOUS for one deploy. Visitors' addresses come from X-Forwarded-For; on a domain behind Cloudflare's proxy, choose Cloudflare under Instance settings → Visitor location. Cap sends nothing to its project: its daily update check, which carries anonymous usage counts and crash reports, is off; remove CAP_UPDATE_CHECK to turn it on.

## Start it

`servera add -t cap`, or press + on a Servera dashboard and type Cap.
