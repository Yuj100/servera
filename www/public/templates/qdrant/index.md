# Qdrant on Servera

Vector database and similarity search for embeddings, with a REST API and a web dashboard.

- Category: AI
- License: Apache-2.0
- Website: https://qdrant.tech
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/qdrant/compose.yaml

## What it creates

- Qdrant: on its own domain (`qdrant/qdrant:v1`)

Generated for it: QDRANT__SERVICE__API_KEY.

## The first sign-in

Every request needs the generated QDRANT__SERVICE__API_KEY, in the api-key header or as a bearer token; without it Qdrant lets anyone read and delete every collection. The dashboard at /dashboard asks for the same key. Only the REST API is published, not gRPC (6334). The key is read at each start: change the variable and redeploy. The health endpoints and /, which shows only the version, stay open.

## Start it

`servera add -t qdrant`, or press + on a Servera dashboard and type Qdrant.
