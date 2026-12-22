# SearXNG on Servera

A private metasearch engine that queries dozens of search engines without tracking you, and the web search for your AI apps.

- Category: AI
- License: AGPL-3.0-or-later
- Website: https://searxng.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/searxng/compose.yaml

## What it creates

- SearXNG: on its own domain (`searxng/searxng:2026.12.18-f1f69fe65`)
- Redis: managed database (`valkey/valkey:9`)

Generated for it: SEARXNG_SECRET.

## The first sign-in

No sign-in: anyone with its address can search, by SearXNG's design. Its limiter is on, so bots and floods from the internet are turned away, while apps in the same project (Open WebUI, AnythingLLM…) query it freely at http://searxng:8080/search?q=…&format=json. To keep it to yourself, make its domain Team only, or remove the domain and use the private address alone. settings.yml and limiter.toml are written to /etc/searxng on the first start and can be edited there (servera ssh -s SearXNG). Set SEARXNG_CONTACT_URL to your email (mailto:…) for Wikipedia and OpenStreetMap.

## Start it

`servera add -t searxng`, or press + on a Servera dashboard and type SearXNG.
