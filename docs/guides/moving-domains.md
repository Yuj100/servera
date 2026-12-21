# Moving to another domain

Servera answers to two names: the dashboard's, and the domain apps get their names under
(`web-shop.apps.example.com`). Both can change after install, from **Settings → Domains**, without
breaking an address on the way ([ADR 0095](../adr/0095-moving-the-installations-domains.md)). It is
also how an installation on a free name under `servera.run` moves to a domain of its own.

## 1. Choose the names

**Change** (or **Use Your Own Domain** on a free name) asks for one domain: the dashboard goes to
`servera.<it>`, apps under `apps.<it>`. **Choose each name** sets them apart, or keeps one of them as
it is. The dialog says which app addresses move.

## 2. Point DNS here

Create the records the page lists where the domain is managed: the dashboard's name and a wildcard
for the apps domain, at this server's address. Behind a Cloudflare Tunnel Servera makes them.

The page checks each new name every few seconds, from outside, until it answers as this
installation with a valid certificate. Nothing else changes meanwhile; **Cancel** stops here.

## 3. Move

**Move** asks for your password (and a code with two-step sign-in). In one step:

- the dashboard answers at its new name; you sign in once there;
- every app address under the old apps domain gets the same name under the new one;
- the other servers check the new address and reconnect there on their own.

**The old names keep answering**: links, bookmarks, API clients, webhooks and DNS records that name
them keep working until you retire them.

If identity providers sign people in, add the new addresses at each before moving (the dialog shows
them and asks you to confirm): `https://<new dashboard>/api/v1/auth/sso/callback` for OpenID Connect,
and for SAML the entity ID and addresses under `https://<new dashboard>/api/v1/auth/saml/`. From the
move on, sign-in through them uses the new address.

## 4. Finish, then retire the old names

After the move the page lists what still names the old addresses, ticking itself where it can tell:

| To do | What to do |
|---|---|
| Servers follow the new address | Nothing, unless one is listed: update Servera on it (Settings → Updates), or set `SERVERA_SERVER_URL=wss://<new dashboard>/api/agent/connect` in its `/opt/servera/.env` and restart its agent |
| Custom domains point at the new names | Change each listed CNAME to the new generated name |
| Services know their new addresses | Redeploy the listed services: they read `SERVERA_PUBLIC_DOMAIN`, a bucket's endpoint, TCP proxy names and other services' domains when deployed |
| Sign-in providers, GitHub App, repository webhooks | Change the addresses shown at the provider |
| Your CLI and apps | `servera login https://<new dashboard>`; pair the iPhone and Mac apps again |

**Move Back** returns to the old names while they still answer. **Retire** stops them answering; type
the old dashboard name to confirm. It cannot be undone, so retire once nothing on the list is left:
from then on the servers dial only the new address. While a server still connects through the old
dashboard name, Retire is refused; update it, or remove it if it is gone for good. Until you retire, nobody can add a name under
the old apps domain.

## From the server

Running the installer with other domains, or changing `SERVERA_PANEL_DOMAIN` and
`SERVERA_BASE_DOMAIN` in `/opt/servera/.env` and restarting, starts the same move: Settings → Domains
shows it, and it switches on its own once the new names answer here (or waits for **Move** there when
identity providers must learn a new dashboard address). If the switch fails, the page says why and
offers **Move** to try again. Cancel it there to keep the current names.
