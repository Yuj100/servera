# Crawl4AI on Servera

A crawler that turns web pages into clean, LLM-ready Markdown and structured data, over an HTTP API and MCP.

- Category: AI
- License: Apache-2.0 (with attribution)
- Website: https://crawl4ai.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/crawl4ai/compose.yaml

## What it creates

- Crawl4AI: on its own domain (`unclecode/crawl4ai:0.9`)

Generated for it: CRAWL4AI_API_TOKEN.

## The first sign-in

No sign-in page: every route but /health needs the generated CRAWL4AI_API_TOKEN as Authorization: Bearer <token>, its MCP server (/mcp/sse) included. The playground at /playground loads without it and takes it in its token bar. For extraction with an LLM, set LLM_API_KEY (or the provider's own key) and LLM_PROVIDER on the service. Deep crawls stay off until CRAWL4AI_ALLOW_DEEP_CRAWL=true.

## Start it

`servera add -t crawl4ai`, or press + on a Servera dashboard and type Crawl4AI.
