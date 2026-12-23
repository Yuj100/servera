# RSSHub on Servera

RSS feeds for thousands of sites that do not offer one, to read in Miniflux, FreshRSS or any other feed reader; needs about 1 GB of memory.

- Category: Content
- License: AGPL-3.0
- Website: https://docs.rsshub.app
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/rsshub/compose.yaml

## What it creates

- RSSHub: on its own domain (`diygod/rsshub:chromium-bundled-2026-12-22`)
- Valkey: managed database (`valkey/valkey:9`)

Generated for it: ACCESS_KEY.

## The first sign-in

No sign-in page: every feed needs the generated ACCESS_KEY, as an open instance is soon used by strangers. Find a route in [RSSHub's docs](https://docs.rsshub.app/routes/) and add the key to its address: https://<domain>/github/issue/DIYgod/RSSHub?key=<ACCESS_KEY>. To share one feed without giving the key away, use ?code= instead, with the MD5 of the route with the key right after it (here of /github/issue/DIYgod/RSSHub<ACCESS_KEY>): it opens that feed only. The service's HTTP logs show each address with its key, to everyone who can see the project. Only the home page is open, and it shows no usage. Some sites turn servers away, and their routes want a cookie or a key of yours as a variable ([the list](https://docs.rsshub.app/deploy/config)). Routes break when their site changes: the image's tag is a date, so set a newer one in the service's settings.

## Start it

`servera add -t rsshub`, or press + on a Servera dashboard and type RSSHub.
