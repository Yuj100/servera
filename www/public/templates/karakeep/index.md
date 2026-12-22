# Karakeep on Servera

Bookmark manager for links, notes and images that tags and summarises them with AI, with full-text search on Meilisearch.

- Category: Productivity
- License: AGPL-3.0
- Website: https://karakeep.app
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/karakeep/compose.yaml

## What it creates

- Karakeep: on its own domain (`ghcr.io/karakeep-app/karakeep:0.36.0`)
- Chrome: private (`ghcr.io/karakeep-app/karakeep-chrome:158.0.8127.88-r2`)
- Meilisearch: private (`getmeili/meilisearch:v1.55.0`)

Generated for it: KARAKEEP_ADMIN_PASSWORD, MEILI_MASTER_KEY, NEXTAUTH_SECRET.

## The first sign-in

admin@example.com (KARAKEEP_ADMIN_EMAIL) with KARAKEEP_ADMIN_PASSWORD. Karakeep makes the first account to sign up its admin, so the template keeps sign-up off and makes that account itself on the first start, through Karakeep's own sign-up on the container's loopback before Karakeep is served on its domain; a failed setup exits and is tried again on the next start. It does so on the first deploy only, so change the password in Karakeep afterwards, not in the variables. Add people under Admin settings → Users. For AI tags and summaries, set OPENAI_API_KEY on the Karakeep service (or add OLLAMA_BASE_URL and INFERENCE_TEXT_MODEL for an Ollama it can reach) and redeploy; without one, bookmarks are still crawled, searched and kept.

## Start it

`servera add -t karakeep`, or press + on a Servera dashboard and type Karakeep.
