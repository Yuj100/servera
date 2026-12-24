# Cron jobs

A service with a **cron schedule** (Settings → Running → Advanced → **Cron schedule**) does not stay
up: it runs its start command (or its image's own command) on the schedule, in UTC, and exits. A run
that comes due while the last one still runs is skipped, never started over it. **Run Now** on its
Overview runs it at once. Like every setting, a schedule applies with the next deploy: until then the
service keeps the one it was deployed with, and Run Now runs what is deployed.

**+ → Cron Job** makes one: a new function, a repository, an image or a [request to a URL](#requests),
for an image the command it runs, and when. Say when in words (`weekdays at 8`, `every 15 minutes`,
`on the 1st at 6:30`) or in cron's own five fields. An hour in words is your own; Servera keeps it as
the UTC it is today, so where clocks change it moves by an hour with them. An hour in cron's fields is
UTC, and so is one in words with `utc` after it.

A new job is deployed only in the environment it was made in, so that a project with a staging does not
do the work twice. Deploy it in another one to have it run there too.

From a terminal, `--cron` puts a new repository or image on a schedule:
`servera add -i ghcr.io/acme/report --cron "0 6 * * *"`. It runs in the linked environment, or the one
of `-e`. A push still deploys a repository's job in every environment that follows its branch, as it
does any service: turn off **Deploy on push** (Settings → Source) where it should not run.

## Requests

A job that only has to call a URL needs no code: **+ → Cron Job → A Request to a URL**, or paste the
URL there, then say when. It is sent with `GET`; the menu beside the URL has the other methods. The rest
is in Settings → Source, and like every setting applies with the next deploy:

| Setting | |
|---|---|
| **URL**, **Method** | an `http` or `https` address; `GET`, `POST`, `PUT`, `PATCH` or `DELETE` |
| **Headers** | one on each line, as `Name: value` |
| **Body** | sent as `application/json` when it is JSON and as `text/plain` otherwise, unless a `Content-Type` header says what it is |
| **Retries** | how often a request that failed is sent again (0–10, none by default): after 1 second, then 2, 4 and so on, or when the `Retry-After` of a busy server's answer (429, 503 and the like) says |
| **Timeout** | how long each try may take (30 seconds by default, an hour at most) |

Write `${{NAME}}` in the URL, a header or the body for a variable of the service, and keep tokens there:
`Authorization: Bearer ${{CRON_TOKEN}}`. For another service's value, add a variable that refers to it.
A header is one line: when a variable in it has a line break, often one pasted along with a token, or
leaves it empty, the deployment or the run fails and says which. It does the same when a variable puts a
space or a line break in the URL, when what is between the braces is no variable's name (`${{API-KEY}}`),
and when the variables make the request too long to send (about 127 KiB in all).

Once ten minutes have passed since the first try, no other is planned, and a `Retry-After` that asks for
a wait beyond them is not followed: the run fails then. A timeout may be longer, but a try that took more
than ten minutes is the last. While a run waits, the ones that come due are skipped.

The request is sent from the environment's private network, so it reaches other services without a
public address: `http://api.servera.internal:8080/jobs/daily`. The run shows the answer and its status.
It fails on a status of 400 or more, when no answer comes in time, and on a redirect, which is not
followed: use the address it leads to ([ADR 0118](../adr/0118-cron-jobs-that-send-a-request.md)).

In a [pull request preview](previews.md) the request is not sent on its schedule: every open pull
request would send the one your production sends. **Run Now** sends it there.

From a terminal: `servera add --url https://… --cron "0 6 * * *"`, with `--method POST` for another
method and `-e staging` for another environment than the linked one. Through the API, it is a service
with `source: {"type": "http", "request": {"url": "…"}}` and a `cronSchedule`; `deploy: true` there
deploys it in every environment, so leave it out and deploy the service in one
(`POST /services/{id}/deployments?environment=…`). In `servera.ts`, it is
`source: { request: { url: "…" } }` with `deploy.cronSchedule`.

## Runs

The service's **Overview** says when the next run is due and lists the last ones, the one that is
running first and then the newest
([ADR 0055](../adr/0055-cron-runs.md)): how long each took, or that it failed and why, in the words
the job printed when it printed any. **Skipped** is one that came due while the one before it still
ran.

Click a run for what it printed, who started it when a person did, and its exit code. One that is
running goes on printing there, and the one you start with **Run Now** opens by itself. While a job
runs, that button is **Stop Run**: the job is asked to end (`SIGTERM`) and has ten seconds for that. The
schedule goes on. A run keeps the last 64 KiB of its output; **Show All** leads to the deployment's
log, which has all of it. For a [request](#requests) the button is **View Log**: the log keeps the first
64 KiB of the answer, and the status. A line of more than 1 MiB comes in pieces; an older server
agent shows nothing from such a line on, not even the status ([upgrade it](upgrading.md)).

The last 100 runs are kept per service and environment. A run that Servera was restarted during is
marked failed, as its end was never heard. The job itself goes on, and what comes due before it has ended is
skipped.

A schedule that matches no date, such as `0 0 30 2 *` (30 February), never runs: a way to switch a job off
and keep it. **Run Now** still works.

A failed run sends the **Cron run failed** alert (`cron.failed`) to the notification channels and
webhooks that receive failed deployments ([alerts](alerts.md)).

Through the API: `cronSchedule` in the request that creates a service makes it a cron job from the start,
and `startCommand` says what it runs. `GET /api/v1/services/{id}/cron-runs?environment=…` lists its
runs, with `limit` for the newest few, and
`POST /api/v1/services/{id}/cron/stop?environment=…` (`servera cron stop`) stops the one that runs.
