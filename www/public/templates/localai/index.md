# LocalAI on Servera

An OpenAI-compatible API that runs open models for text, images, audio and embeddings on your server's CPU.

- Category: AI
- License: MIT
- Website: https://localai.io
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/localai/compose.yaml

## What it creates

- LocalAI: on its own domain (`localai/localai:v5.2.0`)

Generated for it: LOCALAI_API_KEY.

## The first sign-in

The web UI asks for the generated LOCALAI_API_KEY; API clients send it as Authorization: Bearer <key>, as to OpenAI. It starts with no model: install one with Browse Model Gallery, which also fetches its backend. Models run on the CPU, so the server's memory must hold the model: about 8 GB for a 7B model at Q4, less for the 1–4B models that suit most servers.

## Start it

`servera add -t localai`, or press + on a Servera dashboard and type LocalAI.
