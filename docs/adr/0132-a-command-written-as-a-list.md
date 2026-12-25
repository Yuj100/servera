# 0132. A command written as a list runs without a shell

- **Status:** Accepted
- **Date:** 2026-12-25
- **Related:** [0013 Config as code](0013-config-as-code.md), [0021 Upgrade compatibility rules](0021-upgrade-compatibility.md),
  [0038 Importing a Docker Compose file](0038-docker-compose-import.md), [#259](https://github.com/servera-build/servera/issues/259)

## Context

A start command is text, and the agent runs it with `/bin/sh -c`. The Compose import wrote a file's `command` and
`entrypoint` into it as `exec …`, quoted for that shell. Docker runs them without one. So an image that has no
shell, as many small and distroless images do not, ran with `docker compose up` and failed here:
`exec /bin/sh failed: No such file or directory`. Such an image could not be given arguments at all.

## Decision

1. **A new optional setting, `deploy.startArgs`:** a program and its arguments, a list that runs as it is. It
   stands beside `deploy.startCommand`. A start command wins, and saving one removes the list.
2. **The import fills it where the file writes `command` and `entrypoint` as lists**, with the image's own
   entrypoint before a `command` that stands alone. Where either is text, the service gets the start command it got
   before. What people type is text too, and runs in a shell as it always has.
3. **Nothing that is stored changes.** Settings without the list read as before, and so does the hash that decides
   whether a container is replaced: an upgrade replaces none, and a service imported earlier keeps its `exec …`. An
   app that does not know the list does not send it, which keeps it; an empty list removes it.
4. **`${{NAME}}` in an argument is a variable of the service itself**, as in a cron job's request
   ([ADR 0118](0118-cron-jobs-that-send-a-request.md)). There is no shell to read `$NAME`. Servera fills it in when
   the container is made, so the settings never hold the value. A name that the service does not have fails the
   deployment and is in its message, as an empty argument would start the app in a way nobody meant. A reference to
   another service is refused as well: a variable of this service can hold it. Where Servera itself repeats a
   deployment to keep a service running, after a failed one or a lost server, a variable that was removed since keeps
   the value it had in the deployment that is repeated: nobody asked for a change, and failing would leave the service
   down.
5. **It is one setting to a person.** The settings show the list on one line, quoted as a shell needs it, and a line
   that is edited there is a start command. The review of changes, Discard and the sync of environments treat both as
   `deploy.startCommand`, because each takes the other's place.
6. **Databases take no list.** Servera reads what a database starts with and adds to it, for archiving, extensions
   and modules. That stays text in one place.
7. **An older agent gets the shell command it got before.** The hash is made of the list before that, so nothing is
   replaced when the agent learns to run it.

## Alternatives considered

- **No shell for a file's command that is text, either.** Docker Compose splits such text into words and runs it
  without a shell too. It stays a start command: that is what text is everywhere else in Servera, and what such a
  file has always become. For an image without a shell, the file writes a list.
- **No shell for any start command that seems to need none.** It changes what runs for services that exist, and
  whether a text needs one (`$PORT`, `&&`, a glob) is a guess.
- **No shell where the image has none.** The same command would then run in two ways, and somebody who changes to a
  slimmer variant of an image would find that nothing reads `$PORT` any more.
- **An array typed into the start command**, as a Dockerfile takes it. Text that begins with `[` is a valid command
  today (`[ -f seed.sql ] && …`).
- **Only a warning in the preview.** The app still could not be given its arguments.
- **References to other services in the arguments.** Resolving them, waiting for those services and showing what an
  app uses all start at its variables, and a variable does the same in one more line.

## Consequences

- An image without a shell runs from a Compose file, and with `startArgs` in `servera.ts`, `servera.json` or the
  API. Its pre-deploy command and its health check command still need a shell.
- `$PORT` in a list is that text, as in Docker. It was so before, because the import quoted it for the shell; the
  guide now says so, and what to write instead.
- New installations of the built-in templates run without the extra shell where the command is a list. One that
  starts `sh -c` itself still has its own.
- Apps from before this release show no start command for such a service. Saving other settings there keeps it.
