# Servera

An open-source alternative to Railway: your apps and databases on your own servers, with a way back from a bad deploy, a deleted database, a careless agent or a lost server.

- License: Apache 2.0, without a paid tier. Source: https://github.com/servera-build/servera
- Current release: v0.1.0-rc.41
- Install on a server (Ubuntu 24.04 or 26.04, 2 GB of memory, ports 80 and 443): `curl -fsSL https://get.servera.build | sudo bash`
- Without a server: Servera for Mac turns the Mac itself into one (https://docs.servera.build/guides/your-own-computer). Download: https://github.com/servera-build/ios/releases/latest/download/Servera.dmg
- Documentation: https://docs.servera.build

## What breaks, and what happens

- **Ship a broken version.** Servera is the first visitor: it opens your pages on the new version before anyone else. When one of them fails, visitors keep the version before.
- **Delete the database.** What you delete is kept for seven days, with its data. Put Back, and every row is there.
- **Let an agent loose.** It has to ask you. Deleting a database waits for a person’s yes, on a phone or a screen.
- **Pull the plug.** The other two servers agree that one is gone, and the standby takes over: 37 seconds, the median of 189 takeovers in a 72-hour test. No confirmed write was lost. Beta: you turn it on.
- **You forgot the WHERE. Go back one second.** Postgres, MySQL and MariaDB: [any second of the past seven days](https://docs.servera.build/guides/backups#point-in-time-recovery-postgres), beside the live database.

Deploy from Git, an image, a Compose file or one of [79 templates](https://servera.build/templates/). Every week a test [restores your database backups](https://docs.servera.build/guides/backups#test-restores). A whole project [moves in from Railway](https://docs.servera.build/guides/import-from-railway), with its data.

Pay for your servers. No meter, no paid tier.

## Templates (79)

- AI: AnythingLLM, Crawl4AI, Dify, Langflow, Langfuse, LibreChat, LightRAG, LiteLLM, LocalAI, Open WebUI, Phoenix, Qdrant, SearXNG
- Analytics: Apache Superset, Matomo, Metabase, Umami
- Automation: Activepieces, Node-RED, n8n
- Business: Odoo
- Communication: Apache Answer, Chatwoot, Gotify, Mattermost
- Content: BookStack, Directus, FreshRSS, Miniflux, Wallabag, Wiki.js
- Design: Penpot
- Developer tools: Flagsmith, Forgejo, Gitea, Meilisearch, NocoDB, Redmine, Unleash
- Finance: Actual Budget, Firefly III, Ghostfolio
- Marketing: Shlink, listmonk
- Media: Audiobookshelf, Navidrome
- Monitoring: GlitchTip, Grafana, Healthchecks, Uptime Kuma, changedetection.io, ntfy
- Productivity: Baserow, Docmost, DocuSeal, Excalidraw, HedgeDoc, Joplin Server, Kanboard, Karakeep, Leantime, Linkwarden, Mealie, Memos, Nextcloud, Outline, Paperless-ngx, Plane, Planka, Snipe-IT, Stirling-PDF, Trilium Notes, Vikunja
- Publishing: Ghost, WordPress
- Security: Infisical, Keycloak, Pocket ID, Vaultwarden
