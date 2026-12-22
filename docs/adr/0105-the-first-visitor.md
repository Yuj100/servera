# 0105. The first visitor of every deploy is Servera

- **Status:** Accepted
- **Date:** 2026-12-22

## Context

A deploy switches when the new version's health check passes. That says that something listens on a
port, or that `/health` answers. It does not say that `/checkout` does. So the first person to open a
page of a new version was a customer, and a version whose second page throws was live until somebody
wrote to say so.

Two things that are true during every deploy were not used:

- **The version before is still running**, healthy, next to the new one, until the switch.
- **The edge knows which pages people really open.** Nobody has to write a list of what to test.

## Decision

Between "healthy" and "live", Servera opens the pages people open on both versions and compares.

1. **When.** The service has a version that serves now, an address people can open, no volume (there the
   old container stops first, so there is nothing to compare with), and is a plain web service: no
   function, no cron job. Everywhere else nothing happens and nothing is said.
2. **Which pages.** `/`, then the pages opened most in the last day, ten in all: only `GET`, only what
   answered with HTML, only what at least three different addresses opened. That last rule keeps out
   the links meant for one person (a password reset, an invitation). A path that looks like signing out,
   unsubscribing, deleting, confirming or a token is never counted, let alone opened. The agent counts in
   memory; the control plane saves the counts once an hour and whenever a visit is planned
   (`service_pages`), without queries and without addresses, so a restart does not forget them. Pages are
   remembered for 30 days and those of the last day come first: a quiet site keeps its list over a weekend.
3. **How.** The agent beside the new containers asks both versions, straight at the container, as the edge
   would: the host people used, `X-Forwarded-*`, no cookies, `Servera-Check` as the browser's name.
   Redirects are compared, not followed.
4. **What holds a deploy.** Only this: the version before answers below 500, and the new one answers 500
   or more, or nothing at all, three times in a row with a moment in between; each time both are
   asked again. A page that is not ready (502, 503, 504, no answer) gets twenty seconds. A 404 where
   there was a page is a note. If the version before fails too, it is not this deploy's doing.
5. **The same visit looks for secrets in what everyone can read**: those pages and the scripts they load
   from the site, `/.env` and `/.git/config`. The agent looks for the values of the service's own
   variables that are clearly secret: sealed ones, passwords of databases, and values in the form of a
   known key. Values never leave the agent and are never written; a finding is a variable's name and a
   page. It holds only for a secret the version before did not show.
6. **Held back is failed.** The deployment ends as `failed`, its containers go, the version before was
   never touched. Every older client understands that. New is `check` on the deployment, a sentence in
   `statusDetail`, and `lastHeld` beside `lastFailed` in the service's state.
7. **Deploy Anyway** runs the same image with the same settings, unchecked, in seconds. It is written to
   the activity log. "It's Meant to Be Public" is said once for a variable's name.
8. **A check that cannot be made never holds a deploy.** An older agent, a server that does not answer, an
   error of ours, or thirty seconds gone: the deploy goes on, and its log and `check` say that it was not
   checked and why.
9. **One switch per service**, on by default: `deploy.pageCheck`.
10. **A pull request's preview** is compared with its version before like anything else, but holds nothing:
    the result is one line in the comment on the pull request.

The step runs once, in `watch`, just before the switch. It keeps no state of its own: a control plane that
restarts in the middle finds the deployment still starting and opens the pages again. So does one whose
agent restarts. An agent that has just started does not know yet whether the version before serves: the
visit waits for it, within its thirty seconds, instead of taking "nobody can say" for "nothing serves".

## What was refused

- **A new status** (`held`). An app from before would not know the word, and nothing else about such a
  deployment differs from one whose health check fails.
- **Comparing what pages say.** Two versions of a page differ, that is why there are two. A rule that
  guesses which difference is a mistake would hold good deploys, and a person who has seen that twice
  presses Deploy Anyway without reading. Whatever cannot be told for certain is a note.
- **A list of pages in the settings**, or scripts to write. What people open is the list.
- **Sending a share of the traffic to the new version** and watching its errors. The first ones to see a
  broken page would be customers again.
- **Watching after the switch and returning by itself.** Another promise, with other ways of being wrong
  (tables changed meanwhile). Later, if at all.
- **Looking for secrets in the control plane.** It could, it has the variables; but then the pages of every
  app would travel to it. The agent has the container's variables anyway.

## Consequences

- A good deploy takes as long as its slowest page: usually a fraction of a second.
- Apps see a few more requests per deploy: up to ten pages, on both versions, and on the new one the
  scripts they load and the two files. An app that prints its requests shows them, from `Servera-Check`.
- It cannot see what is behind a sign-in (it is not signed in), a page that answers 200 with an error in
  it, and what breaks only under load. The guide says so.
- What the new version did before it was opened has happened: its pre-deploy command, changes it makes to
  tables when it starts. If they broke the version before, both fail and nothing is held.
