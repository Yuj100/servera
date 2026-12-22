# servera.build

The project's site at `servera.build`: the home page, and the privacy policy and support page the
App Store links to.

| Path | Page |
|---|---|
| `/` | Home: what Servera is, the platform, the Mac app and agents, the templates, moving a project in |
| `/templates/` | The template gallery, by category, with search |
| `/templates/<key>/` | One page per template: what it creates, which secrets are generated, how the first sign-in is protected, how to start it |
| `/privacy` | Privacy policy for the app, the push relay and this site |
| `/support` | Where to get help |
| `/index.md`, `/llms.txt` | The home page in Markdown, and a short guide to the project for AI assistants |
| `/sitemap.xml`, `/robots.txt` | For search engines; every crawler is allowed, AI search and training included |

`build.py` writes everything in `public/` from:

- `src/home.html`, `src/site.css` and `src/site.js`: the home page's markup, the shared stylesheet and
  the page's script (the canvas, tabs and other moments that play once when they come into view);
- the privacy and support text inside `build.py`;
- each template's `compose.yaml` (its description, licence, website, services and secrets) and the
  table in `docs/guides/template-sign-in.md`, for the template pages; a template is listed
  there before its page says how to sign in;
- the mark in `web/src/app/mark.ts`, the template gallery from `templates/`, the Mac recording in
  `docs/images/mac-folder-drop.mp4`, and the release from the newest git tag.

Edit those, not the HTML, then build and commit `public/`:

```bash
python3 www/build.py
```

`--og` also renders the social preview images with headless Chrome: `public/og.png` for the site and
one per template in `public/og/templates/`.

The page follows the dashboard's design: its colours, type and surfaces, the product drawn from its
own parts rather than screenshots, a few words per section, and numbers only where the docs back
them. Motion plays once, and not at all with reduced motion.

It runs as a Servera service on the project's own installation (nginx, `Dockerfile`, root directory
`www`), with the custom domain `servera.build`. It deploys on its own when a push to `main` changes
a file under `www/` (watch path `/www/**`); pushes that touch only the rest of the repository leave
it alone. To try it before a push, build the image and open it on port 8080:

```bash
docker build -t servera-www www && docker run --rm -p 127.0.0.1:8080:8080 servera-www
```
