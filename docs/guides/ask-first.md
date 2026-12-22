# Ask first

An agent that signs in as you can do what you can. **What would lose data, or open it to strangers,
waits for your yes. Everything else is done at once.**

> **Claude Code wants to delete postgres in shop / production**
> 2.1 GB, 41 tables · 3 services use it · Last tested backup: today 03:00
>
> Don't Allow · **Allow Once**

Servera writes the question from what it measures at that moment, never from what the agent says. Only
the agent's name is its own word.

## Where you answer

- On your phone, when an app is [paired](phones.md): a notification.
- In the dashboard: a row in the [list of what needs you](needs.md). **Not Now** or Escape goes back without an
  answer; the question stays in the list until its time is over.
- At the address the terminal prints: `Waiting for your yes: https://servera.example.com/approve/… (10 minutes)`.

The agent waits, and goes on by itself after your yes. **Allow Once** is for this one call: the same call
again, or with one character changed, is a new question. So is a call whose question is no longer true:
somebody changed the same settings in the meantime.

**Take Back** on the same page undoes a yes, until the call has come or the hour is over. What the agent has
open in the database is closed within seconds.

After **Don't Allow** or **Take Back**, the agent is told not to try another way, and the same call is refused
for ten minutes without asking you, from any of your tokens. Without an answer it is refused after ten minutes.

An answer needs the role the action needs, and a person: the dashboard or a paired app, never a token.

## What waits

| | |
|---|---|
| **Deleting** | a database, a volume, a bucket, an environment, a project, a workspace |
| **Writing over data** | restoring a backup, importing, rebuilding a database, copying from Railway again. Not into an empty database |
| **Inside a database** | a shell in its container (`servera ssh`, `servera connect`, `exec-command`) and SQL that writes. This yes is **Allow for an Hour**: it covers that database and that token, and what a session started ends with it |
| **Around a database** | its image, its start command, and [variables that make it run other code](variables.md#shared-variables-and-databases); also when these are copied from another environment |
| **Opening** | a database to the internet; what only your team could open; a version that was [held back](first-visitor.md) because it shows a secret |
| **Backups** | keeping fewer of them, or making them less often |
| **Letting others in** | an invitation, a higher role, moving a project to another workspace, running a pull request from a fork |

Pull-request previews are copies: there, only opening something waits.

Deploys, variables, domains, logs, new databases, reading a database and deleting an app without data do
not wait. A deleted app can be [put back](deleted.md). What nothing puts back, a token cannot do at all:
deleting a backup, and emptying Recently Deleted.

## Which tokens ask

New tokens and new sign-ins of the command line. Tokens made before this version keep working as they
did: **Settings → You → Agents and Tokens** and `servera token list` say which do not ask. **Ask First** in a
token's ⋯ menu changes that. **Stop Asking…** is there too, for a script that restores a backup every night;
only a person at a screen can choose it.

You, in the dashboard and in the apps, are never asked.

When `servera login` runs in a folder that is linked to a project, the page that approves it asks what it
is for. **My agent, on this project** makes a token that sees only this project and ends after 30 days; it is
chosen already when an agent ran the command. **Me, everywhere** can do everything you can.

## In scripts

A held call answers `409` with the code `needs_approval` and the question. Send the same call again after
the yes; `GET /approvals/{id}?wait=30` waits for it. When you save a service's settings, send back the
`X-Servera-Settings` header they were read with: `412` says that somebody changed them since. The command line and the
[MCP server](mcp.md) do both by themselves. An older command line shows the question as an error: allow it,
then run the command again.

A token can ask 60 times in an hour, and 20 questions of yours can wait at once; more get `429`, which says
when to try again.

Some MCP clients give up on a tool after a minute. The question stays; when the agent calls the tool again
after your yes, it goes through.

## What it does not stop

This keeps an agent from losing data by Servera's own doors. It is not a wall around the data:

- **Code it ships.** An app that has `DATABASE_URL` can delete every row, and an agent that deploys the
  app writes that code. So can a command in the app's own container.
- **Passwords it can read.** An agent with a member's rights sees a project's variables, a database's
  password and a bucket's keys among them. With a database that is already open to the internet, or a
  bucket, it needs nothing else. [Sealed variables](variables.md) cannot be read.
- **Databases Servera does not know as one**: a database you run from an image of your own, as a plain
  container. Its volume still waits.
- **Your browser.** An agent that drives a browser where you are signed in acts as you.
- **What a session prepared.** An hour ends with everything that was started in it, but a trigger or a
  function that was written into the database stays, and MySQL, MariaDB and MongoDB may finish a statement that
  was running.
- **Tokens that do not ask**, and a yes given without reading.

[Backups](backups.md) in another place, and a token for one project, are for the rest.

Every step is in the [Activity Log](workspaces.md#activity-log), with the token and the agent that took it,
and each question with who answered it.

The reasons: [ADR 0108](../adr/0108-ask-first.md).
