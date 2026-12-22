# 0104. Servera updates itself in a window, within the series it runs

- **Status:** Accepted
- **Date:** 2026-12-22

## Context

An upgrade is one button and a password ([ADR 0022](0022-one-click-upgrades.md),
[ADR 0070](0070-one-click-upgrade-of-every-server.md)), and a release that fixes a security issue
stays on Projects until it is installed ([ADR 0069](0069-update-notice-and-release-notes.md)). Both
need somebody who looks. An installation that nobody opens for a month runs a month-old release,
security fixes included, and the people who look least are the ones who would gain most.

ADR 0022 (point 6) left updating by itself for later: off by default, patch releases only, in a
window the owner sets, on the same path. Services already update their image in such a window
([ADR 0053](0053-automatic-image-updates.md)).

## Decision

1. **Off until somebody turns it on**, in Settings → Updates → **Update automatically**, with the
   days and hours in UTC, as services have them. Turning it on or moving the window asks for what an
   upgrade asks for: a dashboard session of an administrator, the password, and a code with two-step
   sign-in on. Turning it off asks for nothing: it only takes something away.
2. **Only within the series that runs.** Servera on 0.4.2 takes 0.4.3 by itself and never 0.5.0. A
   new series changes how something works, and is a person's decision.
3. **Nothing that asks for a person.** A release's notes have a section "Upgrade notes" when
   something has to be done or known first. When a release on the way has such a section, and it does
   not say "Nothing to do", Servera leaves the upgrade to a person, and the row says so.
4. **The same path as the button**: the upgrader container, the backup before, back by itself when
   the new version does not start, then the other servers one at a time. It waits while a deploy
   runs (not for one from more than a day ago, which waits for a server that stays away), while an
   upgrade is under way and while its own server's agent is away, and looks again every five minutes
   while the window is open. It also waits for what a restart would break off,
   which does not go on afterwards as a deploy does: a backup, a restore, an import, a point-in-time
   recovery, the rebuild of a database, a service on its way to another server, a move from Railway,
   and a cron run. The button refuses during those, and says which one it is. A cron run counts only
   while it is younger than 50 minutes, less than the shortest window, and only when the run before it
   began at least ten minutes earlier, so that no job can hold every update back. Nor can a server that
   is gone: a deployment that waits for it does not count, nor a rebuild that has switched for half an hour.
5. **Each release is tried once.** One that failed is not tried again the next night: Settings →
   Updates and Projects say that it failed and why, and Try Again is a person's button. The next
   release of the series gets its own try. Turning it off and on again forgets the failed one.
6. **Nobody watching changes nothing.** The control plane follows an upgrade it started and closes one
   that failed or went quiet, so a failed night is on Projects in the morning without anybody having
   had the page open. The activity log has the upgrade, marked as Servera's own.

## Alternatives considered

- **On by default.** Most installations would be better off, but restarting somebody's control plane
  at night is theirs to allow. Asking for it during installation can come later.
- **Every release, new series included.** They change screens and behaviour; finding that in the
  morning, unasked, is the surprise this must not be.
- **Only releases marked as security fixes.** Bugs that lose data are not always marked so, and
  the releases of a series carry fixes only.
- **A timer on the host that runs `upgrade.sh`.** It works without a control plane, but knows nothing
  of deploys on their way, of the other servers or of the notes, and nobody sees it in the dashboard.
- **Trying a failed release again every night.** Each try restarts Servera twice and ends the same way.

## Consequences

- `settings` gains `auto_upgrade`: the window and the release tried last. The upgrade's record
  (`upgrade_plan`) says whether Servera started it.
- `PUT /system/upgrade/auto` sets or clears the window; `GET /system/upgrade` says the window, the
  release it takes next, or the one it leaves to a person.
- "Upgrade notes" now steer something: a release whose notes leave the section out, or say "Nothing to
  do", is installed at night by installations that ask for it. The section is part of the release's
  checks (`docs/guides/upgrading.md`).
- An administrator who signs in through an identity provider, without a password of their own, cannot
  confirm, and so cannot turn this on, as they cannot upgrade.
