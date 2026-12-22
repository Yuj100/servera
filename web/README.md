# Servera dashboard

The web dashboard for Servera: a React single-page app that talks to the control plane's
JSON API (`/api/v1`). The production build is embedded into the Go binary (`web/embed.go`
serves `web/dist` with an SPA fallback), so there is no separate web server to run.

## Stack

React 19 + TypeScript (strict), Vite, Tailwind CSS v4, TanStack Router (code-based routes)
and TanStack Query, `@xyflow/react` for the project canvas, Radix primitives (dialog,
dropdown menu, tabs, tooltip), `cmdk` for the repository picker, `sonner` for toasts,
`lucide-react` icons and Inter (self-hosted through `@fontsource-variable/inter`).

## Development

Requirements: Node.js 22+ and a running control plane (API on `http://localhost:8080`).

```sh
cd web
npm install
npm run dev        # http://localhost:5173
```

The Vite dev server proxies `/api` to `http://localhost:8080` (override with
`SERVERA_API=http://host:port npm run dev`). The proxy keeps the browser's `Host`, so the
API's same-origin check for mutating requests passes, and it never buffers server-sent
events (`text/event-stream`), so live logs stream in real time. The control plane also
allows `http://localhost:5173` as a development origin.

Useful scripts:

| Command             | What it does                                         |
| ------------------- | ---------------------------------------------------- |
| `npm run dev`       | Dev server with hot reload on port 5173              |
| `npm run build`     | Type-check (`tsc -b`) and build into `web/dist`      |
| `npm run lint`      | ESLint (typescript-eslint, React hooks rules)        |
| `npm run typecheck` | Type-check only                                      |
| `npm run openapi`   | Write `src/lib/openapi.gen.ts` from the API document |
| `npm run preview`   | Serve the built `dist/` locally                      |

## Production build

```sh
npm run build
```

The output goes to `web/dist` (the directory is emptied first; `web/embed.go` lives
outside it). Rebuild the Go binary afterwards so it embeds the new files. Hashed files in
`dist/assets/` are served with immutable caching; `index.html` with `no-cache`.

## Layout

```
src/
  app/          router, query client, the frame: bar, account, state control, shortcuts
  components/   what more than one feature draws: Pane (groups and rows of settings and lists),
                Page, Closer (a page one step closer), and in ui/ the primitives (Button, Dialog,
                Menu, Input, ...)
  features/
    add/        starting anything: one field and its list, as a page, in a dialog and on
                an empty map
    agents/     agents and tokens: setting an agent up, and the list of both
    auth/       the door: first run, sign-in, CLI login, invitations
    backups/    the pages of a database's and a volume's backups
    compose/    import from a Docker Compose file: the file and its map
    database/   a database's Data (browse, query, health) and its settings
    deleted/    Recently Deleted
    functions/  a function's code and its requests
    logs/       lines, wherever they are read: a project's and a service's logs, a build's
    new/        the page that starts a project: Add
    nodes/      Servers, and a server's page
    observability/  an environment's Health, and the chart every page draws with
    project/    a project: its map, what waits for a deploy, environments, settings
    projects/   Projects
    railway/    the import from Railway (what follows it is on the project's map)
    search/     Search: what there is to find and to do, and in which order
    service/    a service: Overview, Deployments, Settings, Terminal
    settings/   the installation's and the person's settings
    variables/  the list of variables, a service's own or the ones a project shares
    volume/     a volume
  lib/
    api.ts      the only module that calls the API (typed functions + SSE URLs)
    types.ts    JSON shapes of the API: generated ones re-exported, the rest by hand
    openapi.gen.ts  generated from docs/api/openapi.json by `make openapi`; not edited
    queries.ts  every query key, and the queries and mutations that more than one
                feature area uses
    places.ts   the places of each distance and the panes of the settings
    format.ts   dates, times, durations and sizes
    words.json  a copy of internal/words/words.json, by `scripts/sync-words.sh`
    logStreams.ts  the EventSource hook of a deployment's log
```

How the pages look and behave, and why, is in [docs/design/experience.md](../docs/design/experience.md).

## Data and feedback

- **Query keys come from `keys`** in `lib/queries.ts`, also for queries that live next to their
  screen, so that every invalidation names the same key as the query it refreshes. ESLint reports
  a key written in place (`eslint/noInlineQueryKey.js`).
- **A query or mutation lives next to the one screen that uses it.** Once a second feature area
  uses it, it moves to `lib/queries.ts`; cache updates go with it, and each screen adds its own
  effects with `mutate(input, { onSuccess })`.
- **Errors of mutations are shown by the global handler** in `app/queryClient.ts`, as a toast. A
  screen that shows the error itself, inline in a form, marks the mutation `meta: { silent: true }`
  and says so in a short comment.
- **Dates and times go through `lib/format.ts`**, which writes them in one locale, `en-GB`: English
  words, the day before the month and a 24-hour clock. A format it lacks is added there.
- **Copying goes through `CopyButton`, `CopyField` or `CopyInline`**; a control of another shape
  uses their `useCopy` from `lib/clipboard.ts`, and one that closes as it copies, such as a menu's
  item, its `copyText`, which says so in a toast.

## Styling and theming

All colors, radii and shadows are CSS variables defined in `src/index.css` (`:root` /
`[data-theme='dark']` and `[data-theme='light']`) and mapped to Tailwind utilities through
`@theme inline` (`bg-surface`, `text-fg-muted`, `border-border`, `bg-accent`, ...). To
restyle the dashboard, change the variables; components never hard-code colors (except
brand colors of database engines and Docker in `ServiceIcon`).

The theme follows the system. **Appearance** in the account menu keeps one of the two instead; the
choice is stored in `localStorage`.

What stands on a pane or over the page takes its own greys: `.pane` and `.over` change the tokens
inside them, so a field or a button is written once and reads on every ground.

### Type and corners

Text sizes and corner radii are steps of a scale in `src/index.css`'s `@theme`, not values of
their own (#85). Pick the step by what the text or the shape is:

| Text | Size | For |
|---|---|---|
| `text-micro` | 12 px | keyboard hints, the labels of a chart |
| `text-caption` | 13 px | the quiet line under a title, an error under a field |
| `text-body` | 14 px | most text: rows, buttons, places in the bar |
| `text-lead` | 15 px | the names in the bar |
| `text-subtitle` | 16 px | the title of a page one step closer, a heading in a page |
| `text-title` | 20 px | a dialog's title |
| `text-heading` | 28 px | the state of a service, a figure that is the point |
| `text-display` | 40 px | the pages of the door |
| `text-hero` | 56 px | a first screen |

| Corners | Radius | For |
|---|---|---|
| `rounded-xs` | 8 px | a small mark |
| `rounded-control` | 12 px | fields, the highlight of a row |
| `rounded-menu` | 16 px | menus |
| `rounded-card` | 20 px | panes, the cards of the map |
| `rounded-panel` | 24 px | what floats over the page |
| `rounded-dialog` | 28 px | dialogs |

Buttons, switches and pills are round. A text step has no line height of its own: a block keeps its
parent's, as `leading-*` sets it. The lint rule `servera/no-arbitrary-size`
(`eslint/noArbitrarySize.js`) reports `text-[13px]` and `rounded-[10px]`; widths, heights and icon
sizes (`size-[18px]`, `max-w-[640px]`) are one-off dimensions and stay as they are.

## Keyboard shortcuts

- `⌘K` / `Ctrl+K`: Search
- `⇧⌘K` / `Ctrl+Shift+K`: Add, to the open project or as a new one
- `1`–`9`: go to a place in the bar
- `Esc`: step back
- `⇧↩` / `Shift+Enter`: deploy the changes that wait
- `?`: show all shortcuts
