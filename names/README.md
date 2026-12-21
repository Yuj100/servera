# servera.run

Free names for Servera installations without a domain of their own
([ADR 0094](../docs/adr/0094-a-free-name-for-every-installation.md)).

| Path | What |
|---|---|
| `site/index.html` | The page at `https://servera.run`: how names work, terms of use, how to report abuse, what is kept |
| `site/.well-known/security.txt` | Security contact (RFC 9116); renew `Expires` before it passes |
| `Dockerfile`, `nginx.conf` | The page as a container, deployed as a Servera service on the project's installation |

Mail to `abuse@servera.run` and `security@servera.run` is forwarded by Cloudflare Email Routing.

## The names service

[`cmd/servera-names`](../cmd/servera-names/main.go) hands the names out and keeps their records
(`names.servera.build`, the `servera-names` project on the project's installation, which deploys it
from `main` when its files change). Built from the repository root with
[`deploy/names/Dockerfile`](../deploy/names/Dockerfile), it runs as one instance with:

| Variable | Value |
|---|---|
| `DATABASE_URL` | A PostgreSQL database of its own |
| `CLOUDFLARE_API_TOKEN` | Zone → DNS → Edit and Zone → Zone → Read for `servera.run` only, sealed |
| `SERVERA_NAMES_ZONE` | `servera.run` |
| `SERVERA_NAMES_TRUSTED_PROXIES` | The edge's networks (the private ranges by default) |

Its API: `POST /v1/claim` (a name for the caller's address), `POST /v1/hold` (a name without any
record, for a private installation, [ADR 0099](../docs/adr/0099-a-private-installation-on-your-mac.md)), `POST /v1/renew` and
`POST /v1/release` with the name and key in `X-Api-User` and `X-Api-Key`, and `POST /update`, the
acme-dns call Caddy's module makes for the certificate challenge. After an abuse report:

```bash
servera-names list
servera-names suspend k7f3q "phishing, report of 2027-01-04"
```

A suspended name loses its records at once and cannot renew; `unsuspend` lets it renew again.

Deploy the page from this directory (linked to the `servera-run` project):

```bash
servera up
```
