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
   the links meant for one person (a password reset, an invitation). An address counts once per page and
   hour (an IPv6 one by its /48), so that nobody decides alone what is opened. A path that looks like doing
   something or like a token is never counted, let alone opened. The agent counts in
   memory; the control plane saves the counts once an hour and whenever a visit is planned
   (`service_pages`), without queries and without addresses, so a restart does not forget them. Pages are
   remembered for 30 days and those of the last day come first: a quiet site keeps its list over a weekend.
3. **How.** The agent beside the new containers asks both versions, straight at the container, as the edge
   would: the host people used, `X-Forwarded-*`, no cookies, `Servera-Check` as the browser's name.
   Redirects are compared, not followed. Two pages at a time, and one request per page at a time: a
   version with one worker and cold caches answers the second page after the first, and asking it again
   while it works would only make it later. The version before gets five seconds for a page: when it hangs,
   that is why somebody deploys.
4. **What holds a deploy.** Only this: the version before answers below 500, and the new one answers 500
   or more, or nothing at all, whenever it is asked in twenty seconds, whatever it answers. What is
   broken is asked once more at the end, together with the version before. A 404 where there was a page is
   a note. If the version before fails too, it is not this deploy's doing. Whatever the agent knows when
   its time is up counts: a page seen broken stays broken when others are left.
   While other services of the environment are being deployed, a broken page waits for them and is opened
   again: a site and its API are often one push. If it cannot be opened again, what was seen counts.
5. **The same visit looks for secrets in what everyone can read**: those pages and the scripts they load
   from the site, `/.env` and `/.git/config`. The agent looks for the values of the service's own
   variables that are clearly secret: sealed ones whatever their name, passwords of databases, and
   values in the form of a known key. A finding is a variable's name and a page. It holds unless the
   version before was seen to show the same value: a key that was replaced and is shown again is a new
   leak, and so is one of which nobody can say. What the app printed is kept with the names of its
   variables in the place of their values.
   A version that went live without a visit, because nothing served before it, is looked at in the same
   way just after. What everybody can read of the version that serves is a row in the one list of what
   needs somebody ([ADR 0101](0101-one-state-one-list.md)), until it is fixed or meant to be public.
6. **Held back is failed.** The deployment ends as `failed`, its containers go, the version before was
   never touched. Every older client understands that. New is `check` on the deployment, a sentence in
   `statusDetail`, and `lastHeld` beside `lastFailed` in the service's state.
7. **Deploy Anyway** runs the same image with the same settings, unchecked, in seconds. It is written to
   the activity log. "It's Meant to Be Public" is said once for a variable's name. Putting back a version
   that was live is not checked either: it differs from the one that serves on purpose, and it is what
   somebody does at night.
8. **A check that cannot be made never holds a deploy.** An older agent, an error of ours, or thirty seconds
   gone: the deploy goes on, and its log and `check` say that it was not checked and why. A visit that is
   cut off is made again for five minutes first, and eight times at most: it may be what takes the server
   down. The time its server is away does not count: a rebooted
   server would come back with a version nobody has looked at. The deployment says that it waits for its
   server; a newer one or Cancel ends that. When the server is lost, the version before runs again elsewhere
   ([ADR 0031](0031-surviving-a-node-loss.md)).
9. **One switch per service**, on by default: `deploy.pageCheck`.
10. **A pull request's preview** is compared with its version before like anything else. A broken page
    holds nothing there, and is one line in the comment on the pull request. A new secret does, and
    places anybody can read (that comment, a commit's status) say only that there is one.

The step runs once, in `watch`, just before the switch. It keeps no state of its own: a control plane that
restarts in the middle finds the deployment still starting and opens the pages again. So does one whose
agent restarts, or whose server falls silent: that is not a visit that took too long. A server that goes
down ends the containers too, and its agent may still say so: that nothing could be compared counts only
once the server has reported again. An agent that has
just started does not know yet whether the version before serves: the visit waits for it, within the same
five minutes, instead of taking "nobody can say" for "nothing serves".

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
- **Several requests to a page at once**, so that one slow answer decides nothing. It was built so
  first, and held good versions back: ten pages asked four times over kept a cold app busy past its time.
- **Calling a page broken after three tries.** An app that answers 500 for eight seconds after it listens
  is common, and is not broken. The price is that a broken one is known after twenty seconds, not seven.
- **Looking for secrets in the control plane.** It could, it has the variables; but then the pages of every
  app would travel to it. The agent has the container's variables anyway.

## Consequences

- A good deploy takes as long as its pages do: usually a fraction of a second. A broken one is known
  after about twenty seconds.
- Apps see a few more requests per deploy: up to ten pages, on both versions, and on the new one the
  scripts they load and the two files. An app that prints its requests shows them, from `Servera-Check`.
- It cannot see what is behind a sign-in (it is not signed in), a page that answers 200 with an error in
  it, and what breaks only under load.
- A page that asks its own public address reaches the version before, and one that needs something only the
  new version has looks broken. The edge's log tells: the same request fails each time that page is opened,
  and never else. Such a page holds nothing, so a page that asks itself for something neither version has
  goes live too. Holding good versions back would cost the check its trust; that one is written in the log.
- What the new version did before it was opened has happened: its pre-deploy command, changes it makes to
  tables when it starts. If they broke the version before, both fail and nothing is held.
