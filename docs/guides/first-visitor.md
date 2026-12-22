# The first visitor

Every deployment has a first visitor. On Servera it is Servera itself: when a new version is healthy,
and before anybody is sent to it, Servera opens the pages people open on both versions and compares
([ADR 0105](../adr/0105-the-first-visitor.md)). When a page that worked is broken, the deployment is
not switched:

> Not switched: /checkout answers 500 on the new version. Visitors still have the version before.

The deployment ends as **Held back**, with the page and what the app printed when it was opened; its log
has what every page answered before and now. Nothing has to be set up.

## When it looks

At a service with a domain whose previous version is running, on every kind of deployment but one:
putting back a version that was live is not checked, because whoever does that may be in a hurry. A
service with a volume is not checked either: two versions never share one, so the old container stops
first. Databases, functions and cron jobs are left alone.

A first deployment has nothing to be compared with. It is looked at for secrets, just after it is live.

A good deployment takes a moment longer than before: as long as its pages take. A broken page is asked
for about 20 seconds before it counts, so that is when you hear of it. A check that could not be made
never holds a deployment back, and the log says why: `Pages not checked. It took longer than 30 seconds.`
If the server loses its connection or restarts meanwhile, the deployment says **Waiting for its server**, and
the pages are opened when it is back. Visitors are not sent to a version there that nobody has looked at.

## What it opens

- `/`, and the pages people opened most in the last day: at most 10 in all. The deployment's log says
  how many: `Opened 8 pages on both versions: the same`.
- Only pages (HTML, asked for with GET) that at least three different addresses opened. A reset link
  or an invitation is opened by one person, and never by Servera. Paths that look like doing something
  (signing out, deleting, confirming, refunding, emptying a cart), or that carry a random part, are left
  out too, in English. The query (`?…`) is dropped.
- As a visitor would, but not signed in: no cookies, the site's own host name, and the user agent
  `Servera-Check`. Its requests do not pass the proxy, so they are not among your requests. What the app
  prints meanwhile is in its log like anything else, and an error counts among its errors.
- Two pages at a time, and never the same page twice at once: a version that has just started is not
  given more to do than a visitor would give it.

Which pages are opened is counted from the [HTTP logs](http-logs.md), each address once per page and
hour, and kept as path and count, without anybody's address. Behind another proxy that Servera does not
know, all visitors seem to have one address: then only `/` is opened.

## What holds a version back

- **A page that worked and does not any more.** The version before answers it below 500; the new one
  answers 500 or more, or nothing, however often it is asked in those 20 seconds. One that works in the
  end holds nothing: the log says `answered 500 at first`. A redirect counts as an answer. Broken on both
  versions holds nothing, nor does a page that is gone: that is a note in the log.
- **A secret everybody can read.** Servera reads those pages and the scripts they load, asks for
  `/.env` and `/.git`, and looks for the values of the service's own variables that are secret:
  [sealed](variables.md#sealed-variables) ones whatever they are called, the passwords of its
  databases, those whose name says so (`…_SECRET`, `…_PASSWORD`), and those in the form of a known key
  (Stripe, GitHub, Slack, a private key and others). It holds the deployment back unless the version
  before was seen to show the very same value:
  `Not switched: STRIPE_SECRET_KEY can be read in /assets/app.js.`

A page that asks its own public address for something, an API route for example, still reaches the
version before, which may not have it yet. When that request fails each time the page is opened, the
page's error holds nothing: the log says so, and the version goes live.

When other services of the same environment are being deployed at that moment, a broken page waits for
them and is opened once more: a site is often ready before the API that was pushed with it.

What the app printed is shown with the name of the variable in the place of its value, and the values
Servera looks for never leave the server it runs on.

## A secret that was there before

If the version before shows it too, or there was none before, nothing is held back: the log warns, and
**web shows everybody a secret** stays in the [list of what needs you](needs.md), and on the service's card
and page, until a version does not show it any more, or you say that it is meant to be public. Replace such
a key: whoever opened the page may have it.

## Deploy it anyway

**Deploy Anyway** on the deployment, or `servera redeploy --anyway`, starts the version that was held
back and switches to it without opening its pages. Nothing is built, so it takes seconds. It starts with
the settings it was held back with, and with the variables of today, as every redeploy does. The activity
log says who did it.

**It's Meant to Be Public** says so once for a variable, in every environment, and deploys the version
that was held back for it. The variable's menu then has **Meant to Be Public** ticked, to take it back.
Names made to be public, such as `NEXT_PUBLIC_…` or `VITE_…`, and keys made for browsers need none of
that.

To turn the check off for a service: **Settings → Running → Advanced → Check pages before going
live**, or `"pageCheck": false` under `deploy` in [`railway.json`](config-as-code.md) and
`servera.ts`. Like the other settings there it counts from the next deployment.

## Previews

The [preview of a pull request](previews.md) is there to be looked at, so a broken page does not hold it
back: the comment on the pull request says which one it is. A new secret does, for the address of a
preview is as public as any. The comment then says only that there is one, not which or where.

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
- Secrets that look like none: a value of fewer than 8 characters, a number, a host, an e-mail
  address or a link, and plain words (`acme-store`, and a passphrase too) unless the variable's name says
  that it is a secret. They may stand in a page by chance.

It can be wrong about a good version whose pages take longer than 20 seconds the first time they are
opened. For that there is Deploy Anyway.

A [health check](health-checks.md) says when a version is ready; this says whether it is as good as
the one before.
