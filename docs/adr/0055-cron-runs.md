# 0055. Cron run history

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

A cron service's runs were lines in its deployment's log ("Cron run started", "finished with exit
code 1"), mixed with its output. Nobody could see at a glance whether last night's job ran, how it
ended, or how long it took, and a failed run told nobody. Railway lists each execution with its
status.

## Decision

1. **Each run has a record** (`cron_runs`): what started it (the schedule, or a person with Run Now),
   its status (running, succeeded, failed, skipped), exit code, why it failed, when it started and
   finished, and the last 64 KiB of its output, whole lines. The output still goes to the
   deployment's log as it is printed.
2. **A skipped run is recorded too**: a run due while the last one runs is part of the history.
3. **The last 100 runs are kept** per service and environment, pruned as each run starts.
4. **A control plane that starts closes the runs it left open** as failed, saying its end was not
   heard: the request that would have told it is gone with the process. The job goes on on its server,
   and its agent knows: a run that comes due meanwhile is skipped, also after a deploy, and a pre-deploy
   command that is asked for again waits until the first has ended. Neither is ended before the time it
   was given is over.
5. **A failed run is an alert**, `cron.failed`. Webhooks and channels keep the list of events they
   were given, so a migration adds it to those that receive `deployment.failed`: someone told of a
   failed deployment wants to know of a failed job.

6. **A person can stop a run** (2026-12-22). A job that hangs held back every run after it for up to a
   day. A stopped run is `stopped`, neither a success nor a failure, and tells nobody.

## Consequences

- The Overview of a cron service shows its runs and when the next is due; Run Now shows its run
  within a second.
- Output beyond 64 KiB is cut from the start, marked with an ellipsis; the full output stays in the
  deployment's log for that log's retention.
