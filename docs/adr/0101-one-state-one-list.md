# 0101. One state, and one list of what needs you

- **Status:** Accepted
- **Date:** 2026-12-22

## Context

Most visits to Servera ask one question: is everything fine? The product answered it in about
thirteen places, and they disagreed.

- A deployment that failed while the one before it kept serving was red on the Projects page and
  green in the project. The page read the newest deployment, the canvas the one that runs.
- The home bar said "Operational" while the server could not be read at all.
- A pull request's preview that crashed made the whole installation look broken.
- A bell, an amber triangle, an update dot, a violet dot, a "failing" chip, a setup checklist, an
  off-site notice and an update notice each knew one thing. None knew them all, so none could say
  "all is well".

## Decision

### One state

`serviceState` (`internal/server/state.go`) is the only code that decides how a service is. The API
sends its answer as `state` wherever a service appears; no screen works it out again.

| Does it serve? | Newest deployment | `is` | `lastFailed` | In words |
|---|---|---|---|---|
| yes | went live | `online` | | Online |
| yes | failed | `online` | yes | Online · last deployment failed |
| no | failed or crashed | `down` | | Down |
| no, on purpose | any | `stopped` | | Stopped |
| never deployed | none | `none` | | Not deployed |

While its server does not answer, a service is `unknown` ("Cannot reach"): nobody can say whether it
serves, so no screen does. A bucket runs nowhere: it is `online` while the storage has it, `down` once that
lost it, and `unknown` while the storage does not answer (asked every minute). `asleep`, `idle` and `scheduled` are ways of serving, with their own word. `doing` says what a newer
deployment is at (`building`, …) and is shown first while there is one. A skipped or cancelled
deployment says nothing about a service.

Counts follow from it. Only `down` counts as failing. A preview's environment is listed, never counted
for its project.

### One list

The server keeps one list of what needs a person: `GET /needs` returns it with four or five **facts**
for when it is empty.

- **A row is a condition, not a message.** One sentence, since when, and the button that leads to where
  it ends. It leaves by itself when it stops being true. There is nothing to mark as read, and no
  history: that is Activity.
- **No row without a button that can end it.**
- Three ranks: `broken` (visitors or data are affected now), `waiting` (nothing is broken yet, but it
  will be, or something waits for a person) and `idea` (worth doing). Only the first two are counted.
- `idea` rows, the `waiting` rows about how the installation is kept, and the forecast that a disk fills
  up, have **Not Now**: hidden for 30 days, for the person who pressed it.
- The list holds only what the person asking may see: a project's rows for its members, servers and
  settings for administrators.
- **"All fine" is a claim, so it needs proof.** It is said only when nothing is broken or waiting *and*
  every fact was measured recently. Otherwise the answer is `unknown`: "Cannot check".
- It is filled in the background and pushed on the change stream, never worked out while a page waits.

The dashboard, the apps, the widget, `servera status` and the `get-status` tool all read this one list.

### What goes

The bell, the triangle, the dots on tabs, the failing chip, the setup checklist, the off-site notice and
the update notice. Each becomes a row, or was one already.

## Consequences

- An older app keeps working: `running`, `deploying`, `failing` and a service's `status` stay, filled
  from the new state. They stop calling a service broken that still answers.
- A new thing to watch for is one function that adds rows; it needs no place on any screen.
- Checking an address asks the public DNS and opens a connection to it, now every ten minutes instead of
  every six hours, so that the fact about addresses is fresh. It sends no request to the app: a domain
  behind Cloudflare is asked for `/.well-known/servera/check`, which the edge answers itself, so a preview
  that sleeps is not woken and nothing is counted as a visit.
- A domain that was live and is not any more is broken; one that never was waits to be set up. The time it
  last was live is kept with it (`domains.reached_at`). A domain behind somebody's own proxy cannot be
  judged and is left out of the fact about addresses.
- One check that fails is no news. A domain that was live is looked at again every minute, and is broken
  once its checks have failed for five minutes (`domains.failing_since`). Until v0.1.0-rc.42 this was
  measured from when it last was live, which after an upgrade can be hours ago: the first check, made
  while the agent was still starting, then called nine working addresses broken. For the same reason
  the checks now begin a minute after Servera does.
- The server checks itself. It cannot tell that its own line to the world is cut, except by the apps
  failing to reach it, which they say as "Cannot reach".
- Notifications keep going out through channels as before. The list is the truth; a notification is a
  copy of one moment of it.
