# Functions

A function is a service whose source is a few files of code instead of a repository or an image:
a webhook receiver, a small JSON endpoint, a cron job that calls an API. You write it in the
dashboard or push it from a folder, and it is live in seconds, without a build
([ADR 0067](../adr/0067-functions.md)). Everything a service has, a function has: domains,
variables, the private network, logs, metrics, cron, putting an older deployment back, change sets,
environments.

## Making one

- **Dashboard:** **+ → Function**. Pick the language and what it starts as (an HTTP API, a webhook
  receiver or a cron job); it is created from that starter, deployed, given a domain when it answers
  HTTP, and opens on its **Code**.
- **CLI:** `servera functions new hello --runtime bun` creates it, writes its files to `./hello`
  and deploys it.
- **MCP:** `create-function`, with files or a starter. One that starts as a cron job is deployed only in
  the environment asked for, or else the linked one.

## Runtimes

| Runtime | Starts from | HTTP | Packages |
|---|---|---|---|
| Bun 1.3 | `index.ts` | `export default { fetch(req) }`, or your own `Bun.serve` | by import: `import { Hono } from "hono@4"` |
| Node 24 | `index.ts` | `export default { fetch(req) }`, or your own server on `PORT` | `package.json` |
| Python 3.13 | `main.py` | `def handler(request)`, or an ASGI or WSGI `app` (FastAPI, Flask) | `requirements.txt`, or a `# /// script` block |
| Deno 2.9 | `main.ts` | `export default { fetch(req) }`, or your own `Deno.serve` | `npm:` and `jsr:` imports |
| Go 1.27 | `main.go` | `func Handle(w http.ResponseWriter, r *http.Request)` in `package main`; Servera writes `main` | the imports, or a `go.mod` |
| PHP 8.4 | `index.php` | every request runs `index.php` (FrankenPHP) | `composer.json`, loaded by `vendor/autoload.php` |

`index.js`, `index.mjs` and `main.ts` work as the entry too (Deno looks for `main.ts` first). A Go
function with its own `main` runs as it is; a cron one defines `Scheduled()`. A PHP cron runs
`scheduled.php`, or `index.php`, from the command line, and no file is ever served as it is, so
`composer.json` and `vendor/` stay private. On Bun and Node, `fetch` gets a
web-standard `Request` and returns a `Response`; TypeScript runs as written, imports without
extensions included. On Python, `handler` gets a Starlette `Request` and may return a `Response`,
a dict or list (JSON), a string, bytes or `None`; it may be `async`.

```ts
// Bun or Node
export default {
  async fetch(req: Request) {
    const { searchParams } = new URL(req.url)
    return Response.json({ hello: searchParams.get('name') ?? 'world' })
  },
}
```

```python
# Python
def handler(request):
    return {"hello": request.query_params.get("name", "world")}
```

## From a repository

A function's files can be a folder of a Git repository instead: **+ → Function**, the language, then
**From a Repository**, with the repository and the folder (`functions/hello`). Each deployment
fetches the folder at its commit, and a push to the branch deploys it again, as a repository's
service does, with its check on GitHub. Hidden files (`.env` included) and installed packages are
left out. Its **Code** shows the files as they were deployed, to read; the folder's name beside
**Test** opens them in the repository, where they are changed.

## How it runs

Deploying copies the files to the server that runs the function and **prepares** them once: the
runtime installs their packages next to them, which the deployment's log shows. The function then
starts on those files with **no network needed to start**, a read-only file system and a writable
`/tmp`, so a package registry that is down never stops a function that was already prepared. A
function that needs a disk mounts a [volume](volumes.md) like any service.

Packages are cached per project on each server: a project's prepares reuse what it downloaded
before, and a running function sees no cache at all.

## Code

A function's **Code** is an editor with its files: in a line above it, or in a column beside it when
there are many. The **⋯** menu adds a file, renames or removes the open one and searches it
(**⌘F**, which also replaces). Typing `process.env.`, `Bun.env.` or `os.environ.get("` offers the
function's variables.

What you change waits at the foot of the window until **Deploy** (**⌘S**, Ctrl+S on Windows and
Linux) saves it and makes it live; **Discard** takes it back. Until then it is only in this window,
also while you look at other pages. The same place then says how the deployment goes, with its log a
press away. When somebody else saved the same file in the meantime, nothing is overwritten: it says
**Changed meanwhile**, and **Compare** shows their lines and yours, to keep one or the other.

**Test** sends the function a request without a domain, and shows the answer and what the function
printed for it. In a stack trace, a line of your own files leads to that line. **⌘↵** sends the
request again from anywhere in the editor. One sent while a deployment is on its way waits for it, so
the new code answers. A function that rests is started for it, as for any request.

## Triggers

- **Requests:** add a [domain](domains.md), or call it from another service on the private network
  as `http://<name>:8080`.
- **Cron:** give it a schedule (Settings → Running → Advanced → **Cron schedule**, or start from the
  Cron job starter). Each run calls `scheduled()` once, or runs the file's top level, then exits; a
  run that comes due while the last one still runs is skipped ([cron jobs](cron-jobs.md)).
- **Worker:** with Settings → Source → **Runs** set to **Always** (`source.mode: "worker"` in the
  API), the code runs and keeps running.
- **Invoke:** `servera functions invoke`, `POST /api/v1/services/{id}/invoke` and the MCP tool
  `invoke-function` send it one request without a domain.

## From a folder

```bash
servera functions pull --service hello --dir hello       # its files, into ./hello
servera functions push --service hello --dir hello       # save them and deploy
servera functions push --service hello --dir hello -w    # and again on every change
servera functions invoke /?name=you --service hello       # one request, its answer printed
servera functions list
```

With `--json`, `new` and `push` print the deployment's log as one JSON object a line, and what is
meant for people goes to stderr.

`invoke` ends with exit code 1 when the function answers 400 or more. With `--json` it prints the
answer with its status, headers and body, and ends with 0 whatever the status is: read `status`.

A folder's dot files, `node_modules`, `__pycache__`, `.venv` and `dist` are left out.

Through the API, `base` in `PUT /api/v1/services/{id}/code` is the `bundle` the code was read with; where
it has changed since, the answer is 412 and nothing is saved.

## Limits

A function is at most 100 files and 1 MiB of text, each file at most 512 KiB; a path has up to four
parts. Something bigger belongs in a repository.

## From Railway

The [Railway import](import-from-railway.md) brings Railway's functions over as Bun functions, their
code included.

## Scaling to zero

A new function that answers requests is **serverless**: nothing of it runs while nobody calls it.
Its server's agent fronts it with a gateway that every request goes through, from its domain and
from its private name alike:

- the first request after a quiet spell starts an instance and waits for it, so it is answered,
  not refused: a few hundred milliseconds on Bun or Node, well under a second on Python;
- an instance nobody called for a minute is **paused**: it keeps its memory, uses no CPU, and
  answers the next request in about 10 ms;
- one paused for 15 minutes is **stopped**, and holds nothing;
- when every running instance has as many requests as it takes, another starts, up to the maximum;
  requests beyond that wait for a free one.

Settings → Scale → **Scale to zero** turns it off (the function then runs like any service). **Instances** tunes
it: instances always running (0 lets it stop), the most it may run (3), requests one instance takes at
once (50), when it pauses and stops, and how long one request may take (60 s, then 504).

The Overview says what runs now (**Idle**, **1 instance**) and what it was asked lately: each path
once, with how long its last answer took, whether it waited for a cold start, and when. One that failed
has a row of its own, in red. Click a request for what the function printed until it was answered.

A function whose code fails to start answers **502** at once, without its output; the Overview shows
why, and the logs have the rest. A serverless function's instances run on one server, the one its
deployment is on; a cron or worker function is never serverless.

Cold starts measured on the dev stack: Bun 0.2 s, Go 0.23 s, PHP 0.32 s, Deno 0.39 s, Python 0.7 s.
