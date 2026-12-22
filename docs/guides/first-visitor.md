# The first visitor

Every deploy has a first visitor. On Servera it is Servera itself: when a new version is healthy, and
before anybody is sent to it, Servera opens the pages people open on both versions and compares
([ADR 0105](../adr/0105-the-first-visitor.md)). When a page that worked is broken, the deployment is
not switched:

> Not switched: /checkout answers 500 on the new version. Visitors still have the version before.

The deployment ends as **Held back**, with the page and what the app printed when it was opened; its log
has what every page answered before and now. Nothing has to be set up.

## When it looks

At a service with a domain whose previous version is running, on every kind of deploy: a push, an
upload, a redeploy, a rollback, a move. A first deployment has nothing to be compared with. Neither
has a service with a volume: two versions never share one, so the old container stops first.
Databases, functions and cron jobs are left alone.

A good deploy takes about as long as before. The whole check ends after 30 seconds at the latest;
one that could not be made never holds a deployment back, and the deployment's log says why:
`Pages not checked. It took longer than 30 seconds.`

## What it opens

- `/`, and the pages people opened most in the last day: at most 10 in all. The deployment's log says
  how many: `Opened 8 pages on both versions: the same`.
- Only pages (HTML, asked for with GET) that at least three different addresses opened. A reset link
  or an invitation is opened by one person, and never by Servera. Paths that look like signing out,
  unsubscribing, deleting or confirming, or that carry a long random part, are left out too, in
  English. The query (`?…`) is dropped.
- As a visitor would, but not signed in: no cookies, the site's own host name, and the user agent
  `Servera-Check`. Its requests do not pass the proxy, so they are not among your requests. What the app
  prints meanwhile is in its log like anything else, and an error counts among its errors.

Which pages are opened is counted from the [HTTP logs](http-logs.md) and kept as path and count,
without anybody's address. Behind another proxy that Servera does not know, all visitors seem to have
one address: then only `/` is opened.

## What holds a version back

- **A page that worked and does not any more.** The version before answers it below 500; the new one
  answers 500 or more, or nothing, three times with a pause between. A redirect counts as an answer.
  Broken on both versions holds nothing, nor does a page that is gone: that is a note in the log.
- **A secret everybody can read.** Servera reads those pages and the scripts they load, asks for
  `/.env` and `/.git`, and looks for the values of the service's own variables that are secret: sealed
  ones, the passwords of its databases, and those in the form of a known key (Stripe, GitHub, AWS, a
  private key and others). Only what the version before did not show holds a deployment back:
  `Not switched: STRIPE_SECRET_KEY can be read in /assets/app.js.` The value never leaves the server
  it was found on, and is written nowhere.

The version before shows it too? Then the log warns, and nothing is held. Such a key has to be
replaced: whoever opened the page may have it.

## Deploy it anyway

**Deploy Anyway** on the deployment, or `servera redeploy --anyway`, starts the very version that was
held back and switches to it without opening its pages. Nothing is built, so it takes seconds. The
activity log says who did it.

A key that is meant to be public (a map's, an analytics token's): **It's Meant to Be Public** on the
deployment says so once for the service, in every environment, and deploys the version that was held
back. The variable's menu then has **Meant to Be Public** ticked, to take it back. Names made to be
public, such as `NEXT_PUBLIC_…` or `VITE_…`, hold nothing back unless the value is a known kind of
secret key.

To turn the check off for a service: **Settings → Deploy → Advanced → Check pages before going
live**, or `"pageCheck": false` under `deploy` in [`railway.json`](config-as-code.md) and
`servera.ts`. Like the other deploy settings it counts from the next deployment.

## Previews

The [preview of a pull request](previews.md) is there to be looked at, so nothing is held back. When a
page is broken that worked in the version before it, the comment on the pull request says so.

## From a terminal, and for agents

`servera up` and `servera redeploy` end with the same sentence and the exit code 1; `--json` has the
pages in `check`. The [tools for agents](mcp.md) fail with the page, both answers and the lines the
app printed, so an agent knows what to fix from its own call.

## What it cannot see

- Pages behind a sign-in: they are opened signed out, so they answer with their redirect.
- A page that answers 200 with an error in its text, or one that only breaks in the browser.
- Anything that breaks under load, later, or for one kind of visitor. Nothing is watched after the
  switch.
- Pages nobody opened in the last days, forms, and API routes that do not answer with HTML.

A [health check](health-checks.md) says when a version is ready; this says whether it is as good as
the one before.
