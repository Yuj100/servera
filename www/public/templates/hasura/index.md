# Hasura on Servera

Instant GraphQL and REST APIs over your Postgres database, with fine-grained permissions, event triggers and a web console.

- Category: Developer tools
- License: Apache-2.0
- Website: https://hasura.io
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/hasura/compose.yaml

## What it creates

- Hasura: on its own domain (`hasura/graphql-engine:v2.51.10-ce`)
- Postgres: managed database (`postgres:18`)

Generated for it: HASURA_GRAPHQL_ADMIN_SECRET, POSTGRES_PASSWORD.

## The first sign-in

The console at /console asks for the generated HASURA_GRAPHQL_ADMIN_SECRET; API clients send it in the X-Hasura-Admin-Secret header. Without it Hasura would let anyone read and change everything, so the template does not start without one. The secret has full access: for an app's own users, set up permissions and HASURA_GRAPHQL_JWT_SECRET instead of putting it in a frontend. It is read at each start: change the variable and redeploy. The template's own Postgres is there as the source default. For another database of the project, add a variable to the Hasura service that refers to it, such as ORDERS_DATABASE_URL with the value ${{Orders.DATABASE_URL}}, redeploy, and in the console choose Data → Manage → Connect Database with that variable's name.

## Start it

`servera add -t hasura`, or press + on a Servera dashboard and type Hasura.
