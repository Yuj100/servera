# Documentation site

[docs.servera.build](https://docs.servera.build), built with [VitePress](https://vitepress.dev) from
[`docs/`](../docs): the guides, the architecture, the decisions (ADRs) and the roadmap.

```bash
npm install
npm run dev      # http://localhost:5173
npm run build    # site/.vitepress/dist
npm run preview  # that build; start it again after another one
```

`prepare.mjs` copies what the site publishes from `docs/` into `content/` (ignored by Git), points
links that leave it at GitHub and escapes placeholders such as `<name>` in prose, so `docs/` stays
plain Markdown that reads well on GitHub and in `servera docs`.

## What is where

- **The first page** is `home.md`: the six things people come for. A seventh takes the place of one. Below
  them the layout lists every guide.
- **The list of guides** is in `.vitepress/config.mjs`: a new guide goes in one of the groups, or lands
  in "More". Its name there is its first line, so that line is short, and a word the dashboard uses.
- **The look** is a theme of our own in `.vitepress/theme`: a layout, Search and one stylesheet, with
  the tokens of the dashboard (`web/src/index.css`) as servera.build has them (`www/src/site.css`).
  Nothing of VitePress's own theme is loaded. When a token changes there, it changes here.

The pages follow the reader's light or dark, use the system's typeface, and work without JavaScript:
the lists are `<details>` and popovers of the browser, only Search and Copy need a script. With less
motion asked for, nothing moves. The only request to another host is the visit counter's, on every
page.

`.github/workflows/docs.yml` publishes it on GitHub Pages on every push to main that changes `docs/`
or `site/`.
