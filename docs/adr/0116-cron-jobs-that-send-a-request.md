# 0116. Cron jobs that send a request

- **Status:** Accepted
- **Date:** 2026-12-23

## Context

Many cron jobs only call a URL: an app has a route that sends the daily mail, and something has to
request it every morning. In Servera that took a function with a few lines of code, or an image with
`curl` and a hand-quoted command, for what is an address, a method and perhaps a header.

## Decision

1. **A source of its own.** `source.type: "http"` with `source.request`: the URL, the method, headers,
   a body, how often a failed request is sent again and how long each try may take. It needs a cron
   schedule, as it does nothing else. It is a service like any other, so variables, environments,
   change sets, runs, alerts and Run Now need nothing new.
2. **A container sends it**, on the service's server and in its environment's network, as every cron
   run: `curlimages/curl` at a version this release names, pinned by digest at deploy (ADR 0029). It
   reaches what the environment's services reach, private addresses among them, and nothing more. The
   control plane sending it would have reached its own network for whoever may add a service, and none
   of the private addresses. An agent of any version can run it.
3. **A run fails on an answer of 400 or more, on no answer in time, and on a redirect.** Followed, a
   redirect could take the headers to another host; ignored, a job that does nothing would look like one
   that works. Every failure is tried again, after 1 second, then 2, 4 and so on; when a busy server
   (408, 429, 500, 502, 503, 504) says when in `Retry-After`, curl waits for that instead.
4. **`${{NAME}}` is one of the service's own variables**, so a token stays out of the settings, which
   everyone who sees the service can read. Another service's value goes through a variable that refers to
   it: renaming, connections and sealed values then work as they do everywhere. An unknown name fails
   the deployment, and so does a value that breaks its header: one with a line break would add a header
   of its own, and curl leaves out an empty one without a word. The message names the variable or the
   header, never the value.
5. **In a preview the schedule does not send it.** A preview copies every service (ADR 0041), and a
   cron job there works on the preview's own databases. A request works on whatever its URL names,
   mostly production, which would get it once more for every open pull request. The scheduler leaves
   these out where it looks for what is due, so nothing is recorded as skipped or failed, and
   `nextRunAt` is absent. Run Now sends it, for whoever tests the job itself.
6. **The deployment's log keeps the first 64 KiB of each answer** and the status, as much as the run's
   record. Other jobs choose what they print; an answer is as long as the other side makes it, and the
   log would have it again with every run.

## Alternatives considered

- **A starter for functions**: code to own and a runtime to update, for one request.
- **An image service with a `curl` command**: works today, and leaves quoting, exit codes and secrets
  to the person.
- **Sending it in previews when its URL is private**: what a variable or a private name leads to is
  known only once it is filled in, and a rule that depends on it is one nobody can foresee.

## Consequences

- A server needs to be able to pull `curlimages/curl` once.
- A run starts a container, about a second, and shows the answer in its output.
- The URL, the headers and the body are together at most 64 KiB.
