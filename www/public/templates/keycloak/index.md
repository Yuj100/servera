# Keycloak on Servera

Single sign-on and identity management with OpenID Connect and SAML, on Postgres.

- Category: Security
- License: Apache-2.0
- Website: https://www.keycloak.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/keycloak/compose.yaml

## What it creates

- Keycloak: on its own domain (`quay.io/keycloak/keycloak:26.8`)
- Postgres: managed database (`postgres:18`)

Generated for it: KC_BOOTSTRAP_ADMIN_PASSWORD, POSTGRES_PASSWORD.

## The first sign-in

admin with KC_BOOTSTRAP_ADMIN_PASSWORD at /admin. It is a temporary account: create a permanent admin, then delete it.

## Start it

`servera add -t keycloak`, or press + on a Servera dashboard and type Keycloak.
