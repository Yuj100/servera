# servera.build

The project's site at `servera.build`: the home page, and the privacy policy and support page the
App Store links to.

| Path | Page |
|---|---|
| `/` | Home: a small company to break, what Servera does on quiet days, and the line that installs it |
| `/templates/` | The template gallery, by category, with search |
| `/templates/<key>/` | One page per template: what it creates, which secrets are generated, how the first sign-in is protected, how to start it |
| `/privacy` | Privacy policy for the app, the push relay and this site |
| `/support` | Where to get help |
| `/index.md`, `/llms.txt` | The home page in Markdown, and a short guide to the project for AI assistants |
| `/sitemap.xml`, `/robots.txt` | For search engines; every crawler is allowed, AI search and training included |

`build.py` writes everything in `public/` from:

- `src/home.html`, `src/home.css` and `src/home.js`: the home page, see below;
- `src/site.css` and `src/site.js`: what every page shares, with the dashboard's tokens for light and
  dark, which follow the reader's setting;
- the privacy and support text inside `build.py`;
- each template's `compose.yaml` (its description, licence, website, services and secrets) and the
  "Signing in" table in `docs/guides/new-project.md`, for the template pages; a template is listed
  there before its page says how to sign in;
- the mark in `web/src/app/mark.ts`, and the release from `CHANGELOG.md`.

Edit those, not the HTML, then build and commit `public/`:

```bash
python3 www/build.py
```

`--og` also renders the home page's social preview (`public/og.png`), which is its first screen, with
headless Chrome; `--og-templates` renders one for each template in `public/og/templates/`.

## The home page

The first screen is a map of a small company: a shop, its Postgres and a standby, on three servers
that hang by their cables. The reader breaks it, by the four ways in the pill or by pulling a plug,
and the map answers as Servera does. The last screen has the same parts and a server that is not
plugged in yet: plugging it in copies the line that installs Servera.

- **Every answer is true.** What the headline and the cards say comes from the guides:
  [deleted things](../docs/guides/deleted.md), [backups](../docs/guides/backups.md),
  [high availability](../docs/guides/high-availability.md) and
  [several servers](../docs/guides/multi-node.md), and the guides of the first visitor (a broken
  version) and of what an agent has to ask for. When one of them changes, change the sentence in
  `home.js`, and the same answer in `home.html`, where it stands in words for a reader without the
  script and for `index.md`.
- **The number that runs was measured:** 37 seconds is the median of the 72-hour test in
  [high availability](../docs/guides/high-availability.md). Other waits are said in words ("A few
  minutes."), because an installation can set them.
- **Sizes are in `home.css` only.** The map is drawn in units of its own; `.stage` has the place of
  every part, once for each shape of the window (wide, upright, a phone, a tall phone). `home.js`
  reads these numbers to move the parts, and `build.py` reads them to draw the cables into the HTML,
  so the page is whole before the script runs and without it. The line of a resting cable is worked
  out in both (`lie`, `even`, `slopes` and `thread`): change them together.
- **`home.js`** has one loop that runs only while something moves. A cable that is plugged in swings
  about its drawn curve; one that is pulled is a rope. The ways are plays, one at a time: a new one
  ends the one before and makes everything well again first. If nobody touches the page, the first
  plug slips twice and falls after 18 seconds, so that a reader who only looks sees an answer too.
- With reduced motion nothing flies or swings, there are no visitors, and the words still change.
  Everything works by keyboard, and what happens is told to a screen reader in one sentence.

It runs as a Servera service on the project's own installation (nginx, `Dockerfile`, root directory
`www`), with the custom domain `servera.build`. It deploys on its own when a push to `main` changes
a file under `www/` (watch path `/www/**`); pushes that touch only the rest of the repository leave
it alone. To try it before a push, build the image and open it on port 8080:

```bash
docker build -t servera-www www && docker run --rm -p 127.0.0.1:8080:8080 servera-www
```
