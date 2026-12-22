# Cron jobs

A service with a **cron schedule** (Settings → Deploy → Cron schedule) does not stay up: it runs its
start command (or its image's own command) on the schedule, in UTC, and exits. A run that comes due
while the last one still runs is skipped, never started over it. **Run Now** on its Overview runs it
at once.

**+ → Cron Job** makes one: a new function, a repository or an image, and when it runs. Say it in
words (`weekdays at 8`, `every 15 minutes`, `on the 1st at 6:30`) or in cron's own five fields.

## Runs

The service's **Overview** lists its runs, newest first, with when the next one is due
([ADR 0055](../adr/0055-cron-runs.md)):

- how it started: **Scheduled**, or **Run by** the person who pressed Run Now;
- how it ended: exit 0, the exit code it failed with, why it could not start, or **skipped** (the
  previous run was still running);
- how long it took, and when it started.

Click a run for the end of its output (its last 64 KiB). The whole output is in the deployment's
log as before. The last 100 runs are kept per service and environment. A run that Servera was
restarted during is marked failed, as its end was never heard; the deployment's log says how it
ended.

A failed run sends the **Cron run failed** alert (`cron.failed`) to the notification channels and
webhooks that receive failed deployments ([alerts](alerts.md)).

Through the API: `GET /api/v1/services/{id}/cron-runs?environment=…`.
