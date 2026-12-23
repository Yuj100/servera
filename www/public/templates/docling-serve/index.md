# Docling Serve on Servera

An API that turns PDF, Office and HTML files into Markdown or JSON for LLMs; pairs with Dify, Langflow and n8n over the private network. Needs about 3 GB of memory.

- Category: AI
- License: MIT
- Website: https://github.com/docling-project/docling-serve
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/docling-serve/compose.yaml

## What it creates

- Docling Serve: on its own domain (`quay.io/docling-project/docling-serve-cpu:v1.43.0`)

Generated for it: DOCLING_SERVE_API_KEY.

## The first sign-in

No sign-in: every conversion needs the generated DOCLING_SERVE_API_KEY in the X-Api-Key header. The page at /ui and the API's docs at /docs open without it, and the page asks for it to convert. Other apps in the project reach it at its private address, port 5001, with the same key. The image is about 4.4 GB, so the first deploy takes a while; the models are in it. A request waits at most 2 minutes for its result: send long documents to /v1/convert/source/async, or raise DOCLING_SERVE_MAX_SYNC_WAIT (seconds).

## Start it

`servera add -t docling-serve`, or press + on a Servera dashboard and type Docling Serve.
