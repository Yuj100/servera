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
  app/          router, query client, app shell (top bar), shortcuts dialog
  components/   shared UI: ui/ primitives (Button, Dialog, Tabs, ...), ServiceIcon
  features/
    add/        starting anything: one field and its list, as a page, in a dialog and on
                an empty map
    agents/     agents and tokens: setting an agent up, and the list of both
    auth/       setup (first run), login, CLI login, invitations
    compose/    import from a Docker Compose file: the file and its map
    database/   a database's Data (browse, query, health) and its settings
    logs/       lines, wherever they are read: a project's and a service's logs, a build's
    new/        the page that starts a project: Add
    nodes/      nodes page
    observability/  an environment's Health, and the chart every page draws with
    project/    project page: canvas, environment switcher, command palette, settings
    projects/   projects grid
    railway/    the import from Railway (what follows it is on the project's map)
    service/    service side panel and its tabs (deployments, logs, variables,
                metrics, settings, backups)
    search/     Search: what there is to find and to do, and in which order
    settings/   the installation's and the user's settings
    variables/  the list of variables, a service's own or the ones a project shares
    volume/     a volume's panel and backups
    welcome/    the steps after the first run
  lib/
    api.ts      the only module that calls the API (typed functions + SSE URLs)
    types.ts    JSON shapes of the API: generated ones re-exported, the rest by hand
    openapi.gen.ts  generated from docs/api/openapi.json by `make openapi`; not edited
    queries.ts  every query key, and the queries and mutations that more than one
                feature area uses
    format.ts   dates, times, durations and sizes
    logStreams.ts  the EventSource hook of a deployment's log
```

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

The theme defaults to dark. The theme menu in the top bar switches between dark, light and
system (follows `prefers-color-scheme`); the choice is stored in `localStorage`.

### Type and corners

Text sizes and corner radii are steps of a scale in `src/index.css`'s `@theme`, not values of
their own (#85). Pick the step by what the text or the shape is:

| Text | Size | For |
|---|---|---|
| `text-micro` | 11 px | badges, keyboard hints, the smallest labels |
| `text-caption` | 12 px | secondary lines, descriptions, errors under a field |
| `text-body` | 13 px | most text: rows, fields, buttons |
| `text-lead` | 14 px | a panel's main text, a section's first line |
| `text-subtitle` | 15 px | headings inside a panel |
| `text-title` | 18 px | a dialog's or a section's title |
| `text-heading` | 22 px | a page's title |
| `text-display` | 28 px | large numbers, a sign-in page's title |
| `text-hero` | 40 px | an introduction page's headline |

| Corners | Radius | For |
|---|---|---|
| `rounded` | 4 px | a highlight inside text |
| `rounded-xs` | 6 px | tags, chips, small icons' tiles |
| `rounded-control` | 10 px | buttons, fields, menu items |
| `rounded-card` | 14 px | cards, canvas nodes, grouped rows |
| `rounded-panel` | 18 px | panels and sheets |
| `rounded-dialog` | 24 px | dialogs |

A text step has no line height of its own: a block keeps its parent's, as `leading-*` sets it.
The lint rule `servera/no-arbitrary-size` (`eslint/noArbitrarySize.js`) reports `text-[13px]` and
`rounded-[10px]`; widths, heights and icon sizes (`size-[18px]`, `max-w-[640px]`) are one-off
dimensions and stay as they are. Tailwind's own `text-xs` (12 px with a 16 px line height) and
`rounded-md`/`rounded-lg` are still in a few places and move onto the scale as those screens change.

## Keyboard shortcuts

- `⌘K` / `Ctrl+K`: Search
- `⇧⌘K` / `Ctrl+Shift+K`: Add, to the open project or as a new one
- `Esc`: close the service panel
- `1`–`6`: switch tabs in the service panel
- `?`: show all shortcuts
