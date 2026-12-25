# Extensions: the contract

What an extension, Servera and the apps say to each other. The reasons are in
[ADR 0129](../adr/0129-extensions.md), and [the guide](../guides/extensions.md#write-one) begins at the beginning.

## The file

`x-servera.extension` in a Compose file with one service. An unknown key refuses it.

| Key | |
| --- | --- |
| `contract` | The version of this API it needs: 1 |
| `level` | The newest level of blocks it sends: 1 |
| `version` | Shown to people; the image's digest is what counts |
| `about` | One sentence, at most 120 letters |
| `permissions` | `services`, `logs`, `needs`, `own-variables`, `build-servers` |
| `links` | Hosts its pages may lead to, beside its own public address |
| `public` | The port that wants a public address |
| `variables` | With `own-variables`: the names it may add, at most 8 |
| `labels` | What its settings, the file's `${VARIABLES}`, are called |
| `groups` | Settings that are added together: `{Hetzner: [HETZNER_TOKEN]}`. Each is written `${NAME:-}`, and is in one group |

Its name is `x-servera.name`. Refused: `build`, `ports`, a second service, directories of the host,
`privileged` and other rights on the host, variables named `SERVERA_*`, an image without a digest to be found, more
than one volume, or one over `/proc`, `/sys` or `/dev`; a command of more than 2,000 letters; and what makes a file
read differently from how it looks: anchors, `<<`, tags, letters that nobody sees. `cap_drop` and `read_only` are not
carried over, and the page says so. `variables` are in capitals, and none that a runtime or a common library reads by itself, such as
`NODE_OPTIONS`, `DATABASE_URL`, `PORT` or `AWS_…`: an extension that set one could turn a service around.

A setting is secret when its name says so (`…_TOKEN`, `…_KEY`, `…_PASSWORD`), required when the file has no default
for it, and called by `labels` or by its name. Settings in `groups` are not asked for until a person presses
**Add Hetzner**. Then all of that group are required; taken out, all of them are empty.

## What an extension calls

`SERVERA_EXTENSION_URL` is where, `SERVERA_EXTENSION_TOKEN` (`srvx_…`) goes along as a bearer token. Installed, the
address is `http://api.extensions.servera.internal/v1`, which only such a container reaches. In development it is
`https://<dashboard>/api/ext/v1`. A token works at its own address only: that of a deployment while it is live or on
its way, one for development for 30 days. Errors are `{"error":{"code","message"}}`, with `path` where a part of what
was sent is wrong: `token` (401), `permission` (403), `not-found` (404), `page` and `invalid` (422), `limit` (429),
`stopping` (503) while Servera starts anew: ask again after `Retry-After`. Unknown keys in an answer are to be ignored.

| Route | Permission | |
| --- | --- | --- |
| `GET /` | | `{id, servera, contract, level, name, permissions, projects:[{id,name}], publicUrl, limits}` |
| `POST /next` | | `{after, wait}` → `{cursor, changed:[topic], leaving, presses:[…]}` |
| `PUT /pages/{page}` | | The page. 204. The same page again changes nothing |
| `DELETE /pages/{page}` | | 204, also where there is none |
| `POST /presses/{id}` | | `{result:"done"\|"failed", say, errors:{field:text}, pages:{page:{…}}, open}` |
| `GET /services` | `services` | `[{id, name, project:{id,name}, environment:{id,name,production}, kind, state, addresses:[], deployment:{id, status, message, by, createdAt}}]`, one for each service and environment |
| `GET /deployments?service=&environment=&limit=` | `services` | newest first: `[{id, service, environment, status, message, commit, by, createdAt, activeAt}]` |
| `GET /logs?after=&limit=&wait=` | `logs` | `{cursor, lines:[{at, service, environment, deployment, replica, stream, level, text, fields}], more}` of all its projects, oldest first. Without `after` it begins now; `after=start` with the oldest kept. `wait` holds the answer until there is a line |
| `PUT`, `DELETE /needs/{key}` | `needs` | `{rank:"broken"\|"waiting", title, detail, page, project}` |
| `GET /variables` | `own-variables` | `[{service, environment, name, live}]`: its own, and whether the running deployment has it |
| `PUT /variables/{service}/{environment}/{name}` | `own-variables` | `{value}`. 409 with the reason: `taken`, `database`, `not-yours` |
| `DELETE /variables/{service}/{environment}/{name}` | `own-variables` | 204 |
| `GET /builds` | `build-servers` | `[{id, service, name, project:{id,name}, environment:{id,name,production}, arch, createdAt}]`: what waits for a build server, the oldest first |
| `PUT /builds/{build}/refusal` | `build-servers` | `{why}`: it adds no server for this build. 404 when that waits no more |
| `GET /build-servers` | `build-servers` | `[{key, name, state, arch, building, places, createdAt}]`: its own |
| `PUT /build-servers/{key}` | `build-servers` | `{arch:"amd64"\|"arm64"}` → one of the list, with `joinCommand` until it has joined. 201 when it is new. 409 `full` |
| `POST /build-servers/{key}/retire` | `build-servers` | It gets no build any more. 204, or 409 `building` |
| `DELETE /build-servers/{key}` | `build-servers` | 204, also where there is none. 409 `building` |

**Projects.** Everything of a project it was not given is answered like what never was: 404. One that moves to
another workspace stays given, and nothing about it changes. Once the extension is
being removed, new `needs`, variables and build servers are refused with 409 `leaving`.

**Services.** `state` is `none`, `online`, `scheduled`, `idle`, `asleep`, `down`, `stopped` or `unknown`. `message` is
the first line; addresses of people are taken out of it and of `by`. 50 deployments come without a `limit`, at
most 200.

**Logs.** The cursor follows the order in which lines arrive, so one that a server sends late is not missed; it can
be older than a line of the page before. Within a page lines are by time. 500 come without a `limit`, at most 1000 or
4 MB, and `wait` is at most 50. `more` says that there is more to read at once, `false` that the reader has caught up:
nothing it may see had arrived behind the cursor. An answer may have no lines, a new cursor and `more`, when the
lines of other projects take long to look through: always go on with the newest cursor. It is text to be sent back
as it came, and stays good when Servera moves or a backup of it is put back: the lines since then follow, none twice.
Values of secrets read `${NAME}`, by the name of the variable; those shorter than 6 letters are not replaced. Where a
secret could be put together from the text and a field, `fields` is `null` and the text has all of the line.

**Needs.** The key and `page` are written like the id of a page; `page` is `home` when it is left out, `title` has at
most 80 letters and `detail` 160. The same key again changes the line and is not announced.

**Variables.** A value is taken literally: `${{…}}` in it is plain text. `not-yours` is a name that is not in the
manifest, or one that no extension sets: `PORT`, `SERVERA_*`, `RAILWAY_*`, and those a shell or a runtime takes code
from, such as `NODE_OPTIONS`. A service gets a variable with its next deployment.

**Build servers.** `id` of a build is that of its deployment, and `arch` is empty while Servera does not know it. `GET /builds`
has those that have no place on any build server, so also those for which one of the installation's own is too busy.
The `key` is the extension's name for a server and is written like the id of a page; `name` is what Servera calls it.
`state` is `starting`, `ready`, `away` (it joined and is not connected) or `retired`; `places` is how many builds it takes at once.
`joinCommand` is run as root on a new Ubuntu 24.04 or 26.04, with `--yes` behind it where nobody answers questions. It holds a secret of
that server alone, and with each `PUT` it is a new one. It is best to close the provider's metadata address to the server first: a build
runs other people's code, and could read the command there. To let one go: retire it, delete it at the provider, then
`DELETE`. A build waits 5 minutes for a server to be added and 10 for it to join, then it fails. `why` has at most 160
letters and is shown on the deployment; it fails at once when no other extension could still add one. An
installation that has no public address refuses the permission ([ADR 0133](../adr/0133-extensions-add-build-servers.md)).

**`/next`** answers at once when something waits, and otherwise after `wait` seconds, at most 50. An unknown `after`
is answered with every topic it may hear: so it is after Servera started again, and it may then be a backup that was
put back, with older pages, `needs` and variables. Look at everything again then, and send the pages and `needs` again,
those that did not change too. What changes within a third of a second is told together. Topics are `services` (a service, its state or a deployment changed),
`variables`, `builds` (one waits or waits no more, or one of its build servers changed) and `settings` (its projects or permissions changed). A press is
`{id, page, action, block, row, input:{…}, by:{id, name}, at}`, handed out once. `by.id` is made for this
extension and means nothing elsewhere. With `leaving: true` it cleans up what it has elsewhere, takes its own
things back and calls `POST /left`; 409 `not-leaving` when nobody asked it to, and 409 `servers` while it has build
servers here.

**A press ends** with `done` or `failed`; `failed` says why, in `say` or by field in `errors`. `say` and each error are
one line of at most 160 letters, `open` is one of its pages. `pages` are stored together with the end, or nothing is.
The end is taken once (409 `ended`), and also after the ten minutes in which it was expected.

**Limits:** 60 writes of pages and 300 calls a minute, 10 calls at a time with those that wait, 100 pages, 3 `needs` at
a time, 5 notifications a day, and 20 changes of the value of one variable an hour. How many build servers it may have at a time and add in an hour is a
person's choice, 2 and 2 to begin with and at most 20: 409 `full` for the one, 429 for the other. Past a limit: 429 with `Retry-After`.
More than one `/next` at a time: the older one is answered at once with nothing. While two deployments run during an
update, only the newer one is told anything: the call of the older one waits for its time and is answered with
nothing. When the newer one fails, the older one is told again, by the same call.

## A page

What `PUT /pages/{page}` takes, and `pages` of a press. A page's name is at most 80 of `a-z`, `0-9`, `.`, `-` and `_`, and
`home` is the first. A key that is not here is refused. All text is plain, on one line, and at most as long as the number
says. [`internal/extui`](../../internal/extui/page.go) checks it, and its `testdata/pages` are examples with what
becomes of them.

| Of a page | |
| --- | --- |
| `title` | 200. Every page but `home` has one: that has the extension's name |
| `under` | The page that Back leads to; without it `home`. Not of `home` |
| `state` | `{is, text, note}`: `is` is `fine`, `working`, `waiting`, `broken` or `off`, the others 80. `home` needs a `text` when it has one |
| `main` | The action of its one main button |
| `menu` | At most 8 actions, behind ⋯ |
| `blocks` | At most 12, with 200 rows together. Each has an `id` of its own, a `kind` and a `title` (80) |
| `actions` | At most 30, by name. A button leads to each |

| Block | |
| --- | --- |
| `rows` | `rows`, at most 100; `add`, the action that adds one; `empty` (80), said when there is none |
| `figures` | `items`: 1 to 4 of `{label, value}`, the label 40 |
| `chart` | A `title`; `unit`: `count`, `bytes`, `percent` or `seconds`; `from`, a time; `step`, the seconds between two values; `series`: 1 to 8 of `{name, values}`, each with as many values, at most 500. `null` is a gap |
| `log` | `lines`: 1 to 200, each 400 |

| Of a row | |
| --- | --- |
| `id` | Its own in the block. At most 80 letters, digits and `.`, `-`, `_`, `:` |
| `title` | 200, or `{"service": id}` or `{"project": id}`: Servera writes the name, also after it changed |
| `state` | As above, in a word |
| `note` | 160 |
| `value` | Words (80), or one of `{"count"}`, `{"bytes"}`, `{"percent"}`, `{"uptime"}`, `{"seconds"}`, `{"money", "currency": "EUR"}`, `{"time": "2026-12-25T13:40:00Z"}`, `{"service"}` and `{"project"}`: Servera writes it out |
| `opens` | Where it leads: one of `{"page"}`, `{"service"}`, `{"deployment"}`, `{"project"}` and `{"link"}`, an `https://` address on a host of `links` or its own public address |
| `press` | Instead of `opens`: the action of its button |
| `menu` | At most 8 actions |

An action is `{label, submit, confirm, danger, fields}`. The label has at most 40 letters and no dots at its end. With a
`confirm` (300), which says what will happen, or `fields` it opens a dialog first, whose button is called `submit`. `danger`
is for what cannot be undone, and needs a `confirm`. Presses of the same action differ in `block` and `row`.

A field is `{id, kind, label, required, value}`, at most 8 in a dialog; `value` is what it starts with. `text` and `lines`
have a `max` of letters (without one 200 and 10,000), `number` has `least` and `most`, `choice` has `options`, at most 50 of
`{value, label}`, and there is `switch`. In `input` each is as its kind, and `null` when it was left empty.

Without `empty`, a list without rows says "Nothing here", and nothing when it has an `add`.

## What the dashboard and the apps call

Under `/api/v1`, for administrators. These are inside the promise of 1.0.

| Route | |
| --- | --- |
| `GET /extensions` | `Extension[]` |
| `GET /extensions/catalog` | `[{id, name, about, source, installed}]`: the reviewed ones |
| `POST /extensions/preview` | `{source}` or `{compose}` → `ExtensionPreview`. `{extension}`, with a `source` when it moved, is for its update |
| `POST /extensions` | `{source, consent, projects:[id], settings:{NAME:value}, buildServers?:{most, hourly}}` → `Extension`. 409 `changed` with a new `preview` when anything differs. 422 with `fields:{NAME:text}` for settings |
| `POST /extensions/development` | `{compose, projects}` → `{extension, url, token, expiresAt}` |
| `GET /extensions/{id}` | `Extension` |
| `PATCH /extensions/{id}` | `{projects, settings, buildServers}`, each only when it changes → `Extension`. 422 as above |
| `POST /extensions/{id}/update` | `{consent, settings, source?}` → `Extension`; the preview with `{extension:id}` says what changes. 409 and 422 as above |
| `POST /extensions/{id}/back` | To the version before the last update → `Extension` |
| `DELETE /extensions/{id}?anyway=` | `{removed, left:[text]}`. Asks it to clean up when something is left; `anyway=true` removes it now |
| `GET /extensions/{id}/pages/{page}?level=1` | `extui.View`, with an `ETag` |
| `POST /extensions/{id}/presses` | `{key, page, action, block, row, seen, input}` → `ExtensionPress`. 409 `changed`: read the page again. 422 with `fields:{id:text}` |
| `GET /extensions/{id}/presses/{press}?wait=25` | `ExtensionPress` |

```
Extension        { id, name, about, version, standing, state, tone, busy, label, heardAt, answers,
                   permissions:[Grant], projects:[{id,name}], settings:[Setting], source, publicUrl,
                   development, projectId, environmentId, serviceId, update?, canGoBack, left?:[text],
                   buildServers?:{most, hourly} }
                   update: {version}
Standing         { reviewed, from }           from: the host and path of its file, "github.com/someone/night-lamp"
Grant            { permission, title, note, projects }  the sentences are Servera's; projects: it holds for
                 those a person chooses
Setting          { name, label, value?, secret, required, set, group? }
ExtensionPreview { consent, name, about, version, standing, image, grants:[Grant], projects:bool,
                   settings:[Setting], links:[host], public:bool, variables:[name], notes:[text],
                   changes?:[{what, from, to}], buildServers?:{most, hourly} }
ExtensionPress   { id, state, say?, open?, fields? }   state: waiting, taken, done, failed, not-taken, unknown
```

`label`, `tone` and `busy` say how the extension is, ready to be drawn: "Running", "Starting", "Last heard from 5 min
ago", "Not heard from yet", "Leaving", "Down". `answers` is false when it has not been heard from for two minutes: its
pages are still shown, its buttons are off, and the page says "Last heard from" with the time.

Refusals look as in the rest of `/api/v1`, `{error, code?}`. A 409 `changed` of an install or an update carries
`preview`, what it asks for now; one of a press carries nothing more. A 422 may carry `fields:{name:text}`: a
setting's name, or a field's id. `open` of a press is the id of a page.

A row of `GET /needs` that an extension wrote has the action `{place:"extension", extensionId, page, url}`, with `url`
leading to `/settings/extensions/{id}` or `/settings/extensions/{id}/{page}`.

**A press** is refused in this order: it does not come from a session or a paired app, or not from an administrator
(403); the page no longer shows this button as it was `seen` (409 `changed`); an answer does not fit (422 with
`fields`). The same `key` of the same person is the same press, and is answered with it before the page is looked at.
It is `not-taken` when nobody took it for 30 seconds or Servera restarted before, and `unknown` ten minutes after it was
taken. What was answered in its dialog is kept in memory only; the activity log says what was pressed and by whom.

A live change (`GET /changes`) of the kind `extension` carries its id as `target` when its pages, state or
presses change. Only administrators get it.

## Installing, updating and removing

**The address** of a file is `https://`, without a user, a `?` or a `#`: it is kept and shown. A page of a file on
GitHub (`/blob/`) is read raw, and is from `github.com/owner/repository`.

**Reviewed** is what [`internal/catalog/extensions.json`](../../internal/catalog/extensions.json) names: the file at a
commit, the SHA-256 of its bytes and the image with its digest. All three match, or it is not reviewed. The list comes
with Servera, so a newer reviewed version is offered after an upgrade of Servera. Others are looked for at their own
address every six hours. None is ever updated by itself.

**Its address** says whose it is, so it is written in one way. On GitHub it names a branch, a tag or a commit; a pull
request, dots in the path and an address that leads on to another one are refused. A commit may be a fork's, and the
page says so.

**Consent** is a hash over the page, the file's bytes, the image's digest and the command it starts with; for an update
also over what is installed. Nobody can have agreed to anything else: installing reads file and image again, and what
a registry says of the image must have the hash it was asked for by. The page names a command and a user of the file's
own, and the variables it gives a value, cut after 60 letters. An update says what is different, each such variable
by its name, and also when something is that it has no line for.

**Its project** is in a workspace that nobody is a member of. Administrators read it as viewers, for logs and
deployments, and no list has it. What is changed there, deleted or moved is refused, for administrators too: that is
what the extension's page is for. Emptying a server moves it as any other app. When its app is down or does not deploy,
administrators have it in `GET /needs`, and phones and channels tell of it whatever projects were chosen for them.

**Each deployment** gets the address and a new token in its environment. They are in none of its variables, and the
environment is stored encrypted. A redeploy, a rollback or a move is a deployment, and so has a new one; the token of
one that ended ends with it.

**`api.extensions.servera.internal`** is a name of the edge in the networks of extensions and in no other. There it
leads to a listener of its own in the control plane (`SERVERA_EXTENSIONS_LISTEN`, `:8082`, not published), and from
another server to the home's door on the mesh, as the buckets' name does
([ADR 0127](../adr/0127-a-private-address-for-buckets.md)). Whoever sends that name from elsewhere finds nothing. A server
whose agent does not know the name yet is given no extension. An extension calls the moment it runs, so an agent leads
the name there before it starts the container; the routes of apps follow once their containers run.

**An update** keeps the version before with all that was agreed to, and Go Back runs it again, on the data as it is
then. What a person had filled in for settings that the new version does not ask for is kept with it, encrypted, and
comes back; a later version that asks for one again gets it too. The version somebody went back from is offered again
at once. Lines and variables that the version that runs may not have are taken back. When a new version does not
start, the one before runs on, and the extension says so ("2.0.0 did not start") until it is updated or put back.

**Removing**: with nothing left in other apps it goes at once. Otherwise `/next` says `leaving`, and it goes with
`POST /left`, or a minute later when nothing is left. Its project waits in Recently Deleted for administrators, and
comes back installed, with what was agreed to and the projects that are still there.

## Who shows what

Every app shows, on the first page of an extension: its name, its standing (a blue seal and "Reviewed by Servera",
or an amber sign and "Not reviewed", each with an explanation a press away), then the page. A press runs in place:
the button is busy; `done` says `say` as a short message and opens `open`; `failed` says why where it was pressed,
beside the fields it is about. After five seconds "Still working on it" may be left without stopping it.
`not-taken`: "It is not answering. Nothing was done." `unknown`: "It did not say whether it finished."
The outlines in `internal/extui/testdata/pages/*.outline.txt` are what must be on the screen, and a test in each app.
