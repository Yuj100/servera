# OpenClaw on Servera

A personal AI assistant that works for you from its web page and your chat apps, on the model provider you choose; needs about 2 GB of memory.

- Category: AI
- License: MIT
- Website: https://openclaw.ai
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/openclaw/compose.yaml

## What it creates

- OpenClaw: on its own domain (`ghcr.io/openclaw/openclaw:2026.12.20`)

Generated for it: OPENCLAW_GATEWAY_TOKEN.

## The first sign-in

OPENCLAW_GATEWAY_TOKEN, on the page's sign-in form. Each new browser is then approved once: leave the page open, open Terminal in the service's ⋯ menu (or servera ssh -s OpenClaw), and run the openclaw devices approve … command the page shows; openclaw devices list lists who waits and who is in. Approve only a browser of your own: it can do everything the assistant can. Then choose a provider and a model under Settings → Models. A key can come from the variables too (OPENAI_API_KEY, ANTHROPIC_API_KEY…), but the model is still chosen there. With another token every browser has to be approved again. Only one address is let in, the service's first domain: to use a domain of your own instead, set OPENCLAW_PUBLIC_ORIGIN to https://<your domain> and deploy. OpenClaw's sandbox needs the server's Docker, which Servera gives to no app, so it is off: the assistant's commands and file tools run in OpenClaw's own container, where they can read its settings and keys and reach the other services of the project, so give it a project of its own. The sandboxed browser is not there, and the image has no browser for the browser tool either.

## Start it

`servera add -t openclaw`, or press + on a Servera dashboard and type OpenClaw.
