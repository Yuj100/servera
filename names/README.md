# servera.run

Free names for Servera installations without a domain of their own
([ADR 0094](../docs/adr/0094-a-free-name-for-every-installation.md)).

| Path | What |
|---|---|
| `site/index.html` | The page at `https://servera.run`: how names work, terms of use, how to report abuse, what is kept |
| `site/.well-known/security.txt` | Security contact (RFC 9116); renew `Expires` before it passes |
| `Dockerfile`, `nginx.conf` | The page as a container, deployed as a Servera service on the project's installation |

Mail to `abuse@servera.run` and `security@servera.run` is forwarded by Cloudflare Email Routing.

Deploy the page from this directory:

```bash
servera up names
```
