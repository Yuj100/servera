# Extensions: the contract

What an extension, Servera and the apps say to each other. The reasons are in
[ADR 0129](../adr/0129-extensions.md); the pages an extension sends are defined by
[`internal/extui`](../../internal/extui/page.go), with examples in `internal/extui/testdata/pages`.

## The file

`x-servera.extension` in a Compose file with one service. An unknown key refuses it.

| Key | |
| --- | --- |
| `contract` | The version of this API it needs: 1 |
| `level` | The newest level of blocks it sends: 1 |
| `version` | Shown to people; the image's digest is what counts |
| `about` | One sentence, at most 120 letters |
| `permissions` | `services`, `logs`, `needs`, `own-variables` |
| `links` | Hosts its pages may lead to, beside its own public address |
| `public` | The port that wants a public address |
| `variables` | With `own-variables`: the names it may add, at most 8 |
| `labels` | What its settings, the file's `${VARIABLES}`, are called |

Its name is `x-servera.name`. Refused: `build`, `ports`, a second service, directories of the host,
`privileged` and other rights on the host, variables named `SERVERA_*`, an image without a digest to be found.

## What an extension calls

`SERVERA_EXTENSION_URL` is where, `SERVERA_EXTENSION_TOKEN` (`srvx_…`) goes along as a bearer token. Installed, the
address is `http://api.extensions.servera.internal/v1`, which only such a container reaches. In development it is
`https://<dashboard>/api/ext/v1`. A token works at its own address only: that of a deployment while it is live or on
its way, one for development for 30 days. Errors are `{"error":{"code","message"}}`, with `path` where a part of what
was sent is wrong: `token` (401), `permission` (403), `not-found` (404), `page` and `invalid` (422), `limit` (429).
Unknown keys in an answer are to be ignored.

| Route | Permission | |
| --- | --- | --- |
| `GET /` | | `{servera, contract, level, name, permissions, projects:[{id,name}], publicUrl, limits}` |
| `POST /next` | | `{after, wait}` → `{cursor, changed:[topic], leaving, presses:[…]}` |
| `PUT /pages/{page}` | | The page. 204. The same page again changes nothing |
| `DELETE /pages/{page}` | | 204, also where there is none |
| `POST /presses/{id}` | | `{result:"done"\|"failed", say, errors:{field:text}, pages:{page:{…}}, open}` |
| `GET /services` | `services` | `[{id, name, project:{id,name}, environment:{id,name,production}, kind, state, addresses:[], deployment:{id, status, message, by, createdAt}}]`, one for each service and environment |
| `GET /deployments?service=&environment=&limit=` | `services` | newest first: `[{id, service, environment, status, message, commit, by, createdAt, activeAt}]` |
| `GET /logs?after=&limit=&wait=` | `logs` | `{cursor, lines:[{at, service, environment, deployment, replica, stream, level, text, fields}]}` of all its projects, oldest first. Without `after` it begins now; `after=start` with the oldest kept. `wait` holds the answer until there is a line |
| `PUT`, `DELETE /needs/{key}` | `needs` | `{rank:"broken"\|"waiting", title, detail, page, project}` |
| `GET /variables` | `own-variables` | `[{service, environment, name, live}]`: its own, and whether the running deployment has it |
| `PUT /variables/{service}/{environment}/{name}` | `own-variables` | `{value}`. 409 with the reason: `taken`, `database`, `not-yours` |
| `DELETE /variables/{service}/{environment}/{name}` | `own-variables` | 204 |

**`/next`** answers at once when something waits, and otherwise after `wait` seconds, at most 50. An unknown `after`
is answered with every topic it may hear. Topics are `services` (a service, its state or a deployment changed),
`variables` and `settings` (its projects or permissions changed). A press is
`{id, page, action, block, row, input:{…}, by:{id, name}, at}`, handed out once. `by.id` is made for this
extension and means nothing elsewhere. With `leaving: true` it cleans up what it has elsewhere, takes its own
things back and calls `POST /left`; 409 `not-leaving` when nobody asked it to.

**A press ends** with `done` or `failed`; `failed` says why, in `say` or by field in `errors`. `say` and each error are
one line of at most 160 letters, `open` is one of its pages. `pages` are stored together with the end, or nothing is.
The end is taken once (409 `ended`), and also after the ten minutes in which it was expected.

**Limits:** 60 writes of pages and 300 calls a minute, 100 pages, 3 `needs` at a time and 5 notifications a day.
Past one: 429 with `Retry-After`. More than one `/next` at a time: the older one is answered at once with nothing.
While two deployments run during an update, only the newer one is told anything: the call of the older one waits for
its time and is answered with nothing.

## What the dashboard and the apps call

Under `/api/v1`, for administrators. These are inside the promise of 1.0.

| Route | |
| --- | --- |
| `GET /extensions` | `Extension[]` |
| `GET /extensions/catalog` | `[{id, name, about, source, installed}]`: the reviewed ones |
| `POST /extensions/preview` | `{source}` or `{compose}` → `ExtensionPreview` |
| `POST /extensions` | `{source, consent, projects:[id], settings:{NAME:value}}` → `Extension`. 409 `changed` with a new preview when anything differs |
| `POST /extensions/development` | `{compose, projects}` → `{extension, url, token, expiresAt}` |
| `GET /extensions/{id}` | `Extension` |
| `PATCH /extensions/{id}` | `{projects, settings}` |
| `POST /extensions/{id}/update` | `{consent, settings}`; the preview with `{extension:id}` says what changes |
| `POST /extensions/{id}/back` | To the version before the last update |
| `DELETE /extensions/{id}?anyway=` | Asks it to clean up; `anyway=true` removes it now |
| `GET /extensions/{id}/pages/{page}?level=1` | `extui.View`, with an `ETag` |
| `POST /extensions/{id}/presses` | `{key, page, action, block, row, seen, input}` → `ExtensionPress`. 409 `changed`: read the page again. 422 with `fields:{id:text}` |
| `GET /extensions/{id}/presses/{press}?wait=25` | `ExtensionPress` |

```
Extension        { id, name, about, version, standing, state, tone, busy, label, heardAt, answers,
                   permissions:[Grant], projects:[{id,name}], settings:[Setting], source, publicUrl,
                   development, projectId, environmentId, serviceId, update?, canGoBack, left?:[text] }
Standing         { reviewed, from }           from: the host and path of its file, "github.com/someone/night-lamp"
Grant            { permission, title, note }  the sentences are Servera's
Setting          { name, label, value?, secret, required, set }
ExtensionPreview { consent, name, about, version, standing, image, grants:[Grant], projects:bool,
                   settings:[Setting], links:[host], public:bool, variables:[name], notes:[text],
                   changes?:[{what, from, to}] }
ExtensionPress   { id, state, say?, open?, fields? }   state: waiting, taken, done, failed, not-taken, unknown
```

`label`, `tone` and `busy` say how the extension is, ready to be drawn: "Running", "Starting", "Last heard from 5 min
ago", "Not heard from yet", "Leaving", "Down". `answers` is false when it has not been heard from for two minutes: its
pages are still shown, its buttons are off, and the page says "Last heard from" with the time.

**A press** is refused in this order: it does not come from a session or a paired app, or not from an administrator
(403); the page no longer shows this button as it was `seen` (409 `changed`); an answer does not fit (422 with
`fields`). The same `key` of the same person is the same press, and is answered with it before the page is looked at.
It is `not-taken` when nobody took it for 30 seconds or Servera restarted before, and `unknown` ten minutes after it was
taken. What was answered in its dialog is kept in memory only; the activity log says what was pressed and by whom.

A live change (`GET /changes`) of the kind `extension` carries its id as `target` when its pages, state or
presses change. Only administrators get it.

## Who shows what

Every app shows, on the first page of an extension: its name, its standing (a blue seal and "Reviewed by Servera",
or an amber sign and "Not reviewed", each with an explanation a press away), then the page. A press runs in place:
the button is busy; `done` says `say` as a short message and opens `open`; `failed` says why where it was pressed,
beside the fields it is about. After five seconds "Still working on it" may be left without stopping it.
`not-taken`: "It is not answering. Nothing was done." `unknown`: "It did not say whether it finished."
The outlines in `internal/extui/testdata/pages/*.outline.txt` are what must be on the screen, and a test in each app.
