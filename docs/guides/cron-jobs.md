# Cron jobs

A service with a **cron schedule** (Settings → Running → Advanced → **Cron schedule**) does not stay
up: it runs its start command (or its image's own command) on the schedule, in UTC, and exits. A run
that comes due while the last one still runs is skipped, never started over it. **Run Now** on its
Overview runs it at once. Like every setting, a schedule applies with the next deploy: until then the
service keeps the one it was deployed with, and Run Now runs what is deployed.

**+ → Cron Job** makes one: a new function, a repository or an image, for an image the command it
runs, and when. Say when in words (`weekdays at 8`, `every 15 minutes`, `on the 1st at 6:30`) or in
cron's own five fields. An hour in words is your own; Servera keeps it as the UTC it is today, so where
clocks change it moves by an hour with them. An hour in cron's fields is UTC, and so is one in words
with `utc` after it.

## Runs

The service's **Overview** says when the next run is due and lists the last ones, the one that is
running first and then the newest
([ADR 0055](../adr/0055-cron-runs.md)): how long each took, or that it failed and why, in the words
the job printed when it printed any. **Skipped** is one that came due while the one before it still
ran.

Click a run for what it printed, who started it when a person did, and its exit code. One that is
running goes on printing there, and the one you start with **Run Now** opens by itself. While a job
runs, that button is **Stop Run**: the job is asked to end (`SIGTERM`) and has ten seconds for that. The
schedule goes on. A run keeps the last 64 KiB of its output; **Show All** leads to the deployment's log, which has all of it.

The last 100 runs are kept per service and environment. A run that Servera was restarted during is
marked failed, as its end was never heard. The job itself goes on, and what comes due before it has ended is
skipped.

A failed run sends the **Cron run failed** alert (`cron.failed`) to the notification channels and
webhooks that receive failed deployments ([alerts](alerts.md)).

Through the API: `cronSchedule` in the request that creates a service makes it a cron job from the start,
and `startCommand` says what it runs. `GET /api/v1/services/{id}/cron-runs?environment=…` lists its
runs, with `limit` for the newest few, and
`POST /api/v1/services/{id}/cron/stop?environment=…` (`servera cron stop`) stops the one that runs.
