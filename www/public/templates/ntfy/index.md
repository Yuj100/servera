# ntfy on Servera

Push notifications to your phone and desktop over HTTP.

- Category: Monitoring
- License: Apache-2.0
- Website: https://ntfy.sh
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/ntfy/compose.yaml

## What it creates

- ntfy: on its own domain (`binwiederhier/ntfy:v2`)

Generated for it: nothing.

## The first sign-in

Starts with NTFY_AUTH_DEFAULT_ACCESS=deny-all. Open a shell with servera ssh -s ntfy and run ntfy user add --role=admin admin to create the first admin account.

## Start it

`servera add -t ntfy`, or press + on a Servera dashboard and type ntfy.
