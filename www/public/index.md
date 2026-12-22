# Servera

Servera runs your apps and databases on servers you own, proves every week that your backups restore, and gives you a way back when you, a bad deploy or your AI agent breaks something. Free and open source.

- License: Apache 2.0, without a paid tier. Source: https://github.com/servera-build/servera
- Current release: v0.1.0-rc.41
- Install on a server (Ubuntu 24.04 or 26.04, 2 GB of memory, ports 80 and 443): `curl -fsSL https://get.servera.build | sudo bash`
- Without a server: Servera for Mac turns the Mac itself into one (https://docs.servera.build/guides/your-own-computer). Download: https://github.com/servera-build/ios/releases/latest/download/Servera.dmg
- Documentation: https://docs.servera.build

## What breaks, and what happens

- **Ship a broken version.** Servera is the first visitor: it opens your pages on the new version before anyone else. When one of them fails, visitors keep the version before.
- **Delete the database.** What you delete is kept for seven days, with its data. Put Back, and every row is there.
- **Let an agent loose.** It has to ask you. Deleting a database waits for a person’s yes, on your phone.
- **Pull the plug.** The two servers left agree that one is gone, and the standby takes over: 37 seconds, the median of 189 takeovers in a 72-hour test. No confirmed write was lost. In beta.

## On quiet days

- **It deploys.** Any Git repository, image, folder or Compose file, or one of [79 templates](https://servera.build/templates/).
- **It tries your backups.** Every week it restores each database in a test, and counts what came back.
- **It goes back in time.** Postgres, MySQL and MariaDB, to any second of the past seven days.
- **It moves you in.** A whole project [from Railway](https://docs.servera.build/guides/import-from-railway), with its databases and a way back.
- **It is where you are.** Browser, Mac, iPhone, terminal. And MCP for [your agents](https://docs.servera.build/guides/agents).
- **It costs nothing.** No meter, no paid tier. Even single sign-on is free.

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
