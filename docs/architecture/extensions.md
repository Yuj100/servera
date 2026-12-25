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
`https://<dashboard>/api/ext/v1`. Errors are `{"error":{"code","message"}}` as in the rest of the API, for a page
with `path` too. Unknown keys in an answer are to be ignored.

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

**Projects.** Everything of a project it was not given is answered like what never was: 404. Once the extension is
being removed, new `needs` and variables are refused with 409 `leaving`.

**Services.** `state` is `none`, `online`, `scheduled`, `idle`, `asleep`, `down`, `stopped` or `unknown`. `message` is
the first line; addresses of people are taken out of it and of `by`. 50 deployments come without a `limit`, at
most 200.

**Logs.** The cursor follows the order in which lines arrive, so one that a server sends late is not missed; it can
be older than a line of the page before. Within a page lines are by time. 500 come without a `limit`, at most 1000 or
4 MB, and `wait` is at most 50. An answer may have no lines and a new cursor: always go on with the newest. Values of
secrets read `${NAME}`, by the name of the variable; those shorter than 6 letters are not replaced. Where a secret
could be put together from the text and a field, `fields` is `null` and the text has all of the line.

**Needs.** The key and `page` are written like the id of a page; `page` is `home` when it is left out, `title` has at
most 80 letters and `detail` 160. The same key again changes the line and is not announced.

**Variables.** A value is taken literally: `${{…}}` in it is plain text. `not-yours` is a name that is not in the
manifest, or one that no extension sets: `PORT`, `SERVERA_*`, `RAILWAY_*`, and those a shell or a runtime takes code
from, such as `NODE_OPTIONS`. A service gets a variable with its next deployment.

**`/next`** answers at once when something waits, and otherwise after `wait` seconds, at most 50. An unknown `after`
is answered with every topic it may hear. Topics are `services` (a service, its state or a deployment changed),
`variables` and `settings` (its projects or permissions changed). A press is
`{id, page, action, block, row, input:{…}, by:{id, name}, at}`, handed out once. `by.id` is made for this
extension and means nothing elsewhere. With `leaving: true` it cleans up what it has elsewhere, takes its own
things back and calls `POST /left`.

**Limits:** 60 writes of pages and 300 calls a minute, 100 pages, 3 `needs` at a time and 5 notifications a day.
Past one: 429 with `Retry-After`. More than one `/next` at a time: the older one is answered at once with nothing.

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

`label`, `tone` and `busy` say how the extension is, ready to be drawn: "Running", "Starting", "Not heard from since
…", "Leaving", "Down". `answers` is false when it has not been heard from for two minutes: its pages are still shown,
its buttons are off, and the page says "Last heard from" with the time.

A live change (`GET /changes`) of the kind `extension` carries its id as `target` when its pages, state or
presses change.

## Who shows what

Every app shows, on the first page of an extension: its name, its standing (a blue seal and "Reviewed by Servera",
or an amber sign and "Not reviewed", each with an explanation a press away), then the page. A press runs in place:
the button is busy; `done` says `say` as a short message and opens `open`; `failed` says why where it was pressed,
beside the fields it is about. After five seconds "Still working on it" may be left without stopping it.
`not-taken`: "It is not answering. Nothing was done." `unknown`: "It did not say whether it finished."
The outlines in `internal/extui/testdata/pages/*.outline.txt` are what must be on the screen, and a test in each app.
