# 0108. Ask first

- **Status:** Accepted
- **Date:** 2026-12-22
- **Builds on:** [0100 Deleted things can be put back](0100-deleted-things-can-be-put-back.md), [0101 One state, one list](0101-one-state-one-list.md), [0072 Internal security review](0072-internal-security-review.md)

## Context

A person signs in once with the command line. From then on their coding agent holds every right they
have, everywhere, with no end. In April 2026 an agent deleted a company's production volume, and its
backups with it, on another platform, with one API call.

Put Back (ADR 0100) already undoes a deletion. It does not undo what is written over, what was opened
to strangers in the meantime, or what a statement did inside a database; and nobody hears of a deletion
before it has happened.

A role cannot express this either. An agent that may deploy may open a shell in the project's
database, and one that needs `admin` for a single thing has all of it.

## Decision

**What would lose data or open it to strangers waits for a person's yes, through every door.
Everything else is done at once.**

1. **Who is asked about.** Calls made with an API token (the API, the command line, `servera mcp`). A
   person at the dashboard or in a paired app is never asked. Tokens have a field `asks`: new tokens and
   new sign-ins of the command line ask; tokens that exist keep working as they are and are listed as
   "Does Not Ask". Only a person at a screen can turn it off for a token.
2. **What waits.**
   - Deleting a database, a bucket, a volume, an environment, a project or a workspace; removing a
     server that still keeps deleted things. Deleting an app without data does not wait: Put Back covers it.
     Nor does a volume that no deploy has mounted yet: it holds nothing.
   - Writing over data that is there: a restore, an import, a copy from Railway, a rebuild and its
     rollback, filling a bucket's gaps from its backup as it is. Into an empty database they do not wait.
   - A shell in a database's container, and SQL that writes; also what would run a command there by itself:
     its image, its start, health and pre-deploy commands, and variables a program loads code from. A
     *shared* variable of such a name asks nothing, because it no longer reaches a database: shared
     variables are for apps, and `NODE_OPTIONS` or `PATH` for all of them is an ordinary day.
   - Opening a database to the internet, or an address that only the team could open, also by giving the
     service a second address or deleting the first. One more address of a port that everyone can reach
     already does not wait.
   - Showing a secret to everyone: Deploy Anyway for a version that was held back for it (ADR 0105), and
     saying that a variable is meant to be public. A version held back only because a page is broken loses
     and opens nothing, so its Deploy Anyway does not wait.
   - Keeping less of a database's backups, or a longer time between them; also by discarding the change that
     turned point-in-time recovery on.
   - Copying settings from another environment that would do one of these to a database here. The question
     names every database it changes.
   - Letting others in, who could then say yes for it: an invitation, a higher role, moving a project to a
     workspace where others can do more with it, running a stranger's pull request.

   Nothing in a preview waits, except opening it. What nothing puts back is a person's alone:
   emptying Recently Deleted (ADR 0100) and deleting a backup. There a token is refused, not asked about.
3. **One gate, and a decision beside every route.** Every declared route passes `declaredHandler`; the
   terminal passes the same function. Each route that changes something says in the route table either how
   it asks (`Ask`) or why it never does (`NoAsk`). A test fails when one says neither, and another calls
   every asking route with a token and expects to be held.
4. **The held call answers `409`** with the code `needs_approval` and the question. The same call,
   repeated, passes **once** after the yes. The yes is bound to the token, the method, the address with its
   query and a hash of the body: one changed character is a new question. It is also bound to **what the
   question was made from** where the call does not say it: the settings it would replace, the ones it would
   copy, the services in an environment. When one of these changed in the
   meantime, the question was about something else, and it is asked anew. In a database one yes covers that
   database and that token for an hour, because a session of forty statements must not be forty questions.
5. **The server writes the question** from what it measures at that moment: the size, the tables, which
   services use it, the last tested backup. Nothing in it comes from the caller except its name, which is
   shown and never trusted. What cannot be measured is said to be unknown; a server that hangs costs the
   question its sizes, not what Servera knows itself.
6. **A person answers**, with a session or a paired app and the role the action needs: never a token. The
   question is a row in the one list of what needs someone, a push to the person's phones (one at a time,
   however many wait, tried again until a phone took it), and a page of its own at `/approve/:id` with two
   buttons. **A yes can be taken back** while it stands: until the call has come, or until the hour is over.
7. **An hour ends.** When it is over, when it is taken back and when its token is revoked, open sessions
   close within seconds, and the server's agent ends what they started in the container: every process that
   carries the session's mark, and PostgreSQL's statements. Without that, a loop left in the background
   would make an hour last for ever.
   It does that with programs of the container, which the session could have replaced, so they run as the
   user whose processes they end and never with more rights than the container has.
8. **The one who asks waits.** The command line and the MCP server hold on and go on by themselves. A
   question without an answer ends after ten minutes, or when what it is about is deleted; what was refused
   stays refused for ten minutes without asking again, for every token of that person. A person has at most
   20 questions waiting, and a token asks at most 60 times in an hour: one that runs wild does not silence
   the others. Questions outlive their token, so revoking it and making another starts none of this again.
9. **It fails closed.** A question that cannot be made (the database behind Servera does not answer) is
   an error, not a pass. Questions live in the database, so a restart of Servera loses none.
10. **The activity log names the token and the agent** for everything they do, and each question with
    its answer.
11. **Signing the command line in** can be for an agent on one project: that token sees only this project
    and ends after 30 days. The page asks only in a folder that is linked to a project, and chooses the
    agent when one ran the command.

## Alternatives considered

- *Ask about everything that changes something.* People say yes without reading to a question that
  comes often. Few questions, each with its consequence, are read.
- *202 instead of 409.* An older command line would report success for something that has not happened.
- *A confirmation by the caller* (a typed name, `--yes`). That is what an agent passes by itself.
- *A role without these rights.* The agent then hands the person a list of things to click, or is given
  `admin` for all of them.
- *Let the caller explain itself in the question.* A steered agent writes a good explanation. What was
  measured cannot be talked round.
- *Ask for each statement in a database.* See 4.
- *Lock a service's settings while a question about them waits.* A person at the dashboard would be stopped
  by an agent's question. The yes is bound to the settings instead.

## Consequences

- A script with a new token that restores over a database every night needs a person to turn the question
  off for it, once.
- An older command line shows the question as an error and works when the command is run again.
- Every new route needs a decision; the test names the ones without.
- A yes is used up by its call, also when the call then fails: the next try asks again.
- Settings are saved whole. `GET /services/{id}/config` now names their state in the header
  `X-Servera-Settings`; who sends it back when saving gets `412` when somebody changed them since. The command
  line and the MCP server do, and make their change again on the current ones. Without the header a save
  replaces what is there, as before.
- Ending what a session started needs `sh`, `tr` and `grep` in the container, which every database image
  Servera offers has. MySQL, MariaDB and MongoDB may finish a statement that was running when the hour ended. A
  program that clears its environment on purpose is not found; neither is what a session wrote into the
  database to run later, as a trigger.
- `servera connect` and the MCP server's writing database tools ask once an hour for each database. Its
  reading ones now use the read-only query (ADR 0042) instead of a terminal, and never ask.
- It is not a wall around the data. An agent that ships code, or that has a database's `DATABASE_URL`,
  can do inside the app what the app can do; one that drives the person's browser acts as the person. The
  guide says so.
