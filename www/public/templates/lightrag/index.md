# LightRAG on Servera

Retrieval-augmented generation over a knowledge graph built from your documents, with a web UI and an API, on the LLM provider you choose.

- Category: AI
- License: MIT
- Website: https://github.com/HKUDS/LightRAG
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/lightrag/compose.yaml

## What it creates

- LightRAG: on its own domain (`ghcr.io/hkuds/lightrag:v1.5.8`)

Generated for it: LIGHTRAG_ADMIN_PASSWORD, LIGHTRAG_API_KEY, TOKEN_SECRET.

## The first sign-in

admin (LIGHTRAG_ADMIN_USER) with LIGHTRAG_ADMIN_PASSWORD in its web UI; API and Ollama clients send LIGHTRAG_API_KEY (X-API-Key, or as their API key). It runs no models: before uploading documents, set LLM_BINDING_API_KEY and EMBEDDING_BINDING_API_KEY on the service (the same key for OpenAI); until then queries fail. For another OpenAI-compatible provider, change LLM_BINDING_HOST, LLM_MODEL and the EMBEDDING_* variables, and choose the embedding model before indexing: it cannot change afterwards.

## Start it

`servera add -t lightrag`, or press + on a Servera dashboard and type LightRAG.
