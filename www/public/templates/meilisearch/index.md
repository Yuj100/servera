# Meilisearch on Servera

A fast, typo-tolerant search engine for your apps, behind a REST API and a master key.

- Category: Developer tools
- License: MIT AND BUSL-1.1
- Website: https://www.meilisearch.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/meilisearch/compose.yaml

## What it creates

- Meilisearch: on its own domain (`getmeili/meilisearch:v1.60.1`)

Generated for it: MEILI_MASTER_KEY.

## The first sign-in

No sign-in: every request carries MEILI_MASTER_KEY or a key made with it. A new release needs MEILI_UPGRADE_DB=true for one start, after a backup.

## Start it

`servera add -t meilisearch`, or press + on a Servera dashboard and type Meilisearch.
