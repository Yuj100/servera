# Servera

Your apps and databases on your own servers, with a way back. An open-source alternative to Railway.

<p>
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/map-dark.png">
  <img src="docs/images/map-light.png" alt="A project in Servera: a website uses an API, the API uses Postgres and Redis, and a worker runs beside them. All of them are online.">
</picture>
</p>

```bash
curl -fsSL https://get.servera.build | sudo bash
```

[One line](docs/guides/installation.md), on Ubuntu 24.04 or 26.04 with 2 GB of memory. No domain? It gets a free name. No server?
[The Mac app](https://github.com/servera-build/ios/releases/latest/download/Servera.dmg) (macOS 26)
turns your Mac into one, and with a free Cloudflare account it opens your apps to everyone.

And on your phone: [Servera for iPhone and iPad](https://apps.apple.com/app/id6848118140), on the App Store.
It tells you when something breaks.

## Go ahead. Break it.

- **Ship a broken version.** Servera [opens your pages on it first](docs/guides/first-visitor.md). When one fails, visitors keep the version before.
- **Delete the database.** It is [kept for seven days](docs/guides/deleted.md), with its data. Put Back, and every row is there.
- **Forget the WHERE.** Postgres, MySQL and MariaDB go back to [any second of the past seven days](docs/guides/backups.md#point-in-time-recovery-postgres).
- **Let an agent loose.** Claude Code, Cursor and others [deploy here over MCP](docs/guides/agents.md), and have to ask you:
  deleting a database [waits for a person's yes](docs/guides/ask-first.md).
- **Pull the plug.** The [standby](docs/guides/high-availability.md) takes over: 37 seconds, the median of 189 takeovers in a
  [72-hour test](docs/guides/high-availability.md#measured). It needs three servers, and you turn it on.

It runs apps from Git, an image, a folder, a Compose file or a [template](https://servera.build/templates/),
and Postgres, MySQL, MariaDB, Redis, MongoDB, buckets, functions and cron jobs.

Every week a test [restores your database backups](docs/guides/backups.md#test-restores). A
project [moves in from Railway](docs/guides/import-from-railway.md), with its databases. A real Mac app.
[Drop a folder on it](docs/guides/drop-a-folder.md) and it deploys. An [extension](docs/guides/extensions.md), of
yours or somebody else's, adds a page to Servera and does only what you let it: a beta. No meter, no paid tier.

[Site](https://servera.build) · [Documentation](https://docs.servera.build) ·
[AI agents](docs/guides/agents.md) · [Changelog](CHANGELOG.md) ·
[Discussions](https://github.com/servera-build/servera/discussions)

Servera is young, a public preview that runs real projects. Read the changelog before you upgrade, and
keep [a copy of your backups elsewhere](docs/guides/backups.md#copies-elsewhere).

## The code

A control plane in Go with a PostgreSQL of its own, an agent in Go on every server, and a dashboard
in React that is part of the control plane's binary. The control plane says what a server should run;
the agent makes it so. [The overview](docs/architecture/overview.md) has the whole picture.

```bash
make dev     # the local stack, at http://servera.localhost (needs Docker, Go and Node.js)
make test    # unit tests
```

| Path | What is in it |
|---|---|
| [`internal/server`](internal/server) | The control plane: the API, deploys, backups, takeovers |
| [`internal/agent`](internal/agent) | What runs on every server: containers, network, builds, the edge |
| [`internal/cli`](internal/cli) | The command line and the MCP server |
| [`web`](web) | The dashboard |
| [`templates`](templates) | One Compose file for each template |
| [`images`](images) | Servera's PostgreSQL, its edge and its function runtimes |
| [`scripts`](scripts) | The installer, the upgrade and the end-to-end tests |
| [`docs`](docs) | The guides, the [decisions](docs/adr/README.md), the [security model](docs/architecture/security.md), the [roadmap](docs/ROADMAP.md) |

The iPhone and Mac apps are in [servera-build/ios](https://github.com/servera-build/ios), the Android app is
in [servera-build/android](https://github.com/servera-build/android), and one for Windows begins in
[servera-build/windows](https://github.com/servera-build/windows). The last two are not released yet.

Before a change, read [CONTRIBUTING.md](CONTRIBUTING.md), and for anything on screen
[the experience design](docs/design/experience.md). Please report a vulnerability in private, as
[SECURITY.md](SECURITY.md) says.

[Apache License 2.0](LICENSE)
