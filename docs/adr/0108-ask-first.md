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
   - Deleting a database, a backup, a bucket, a volume, an environment, a project or a workspace; removing a
     server that still keeps deleted things. Deleting an app without data does not wait: Put Back covers it.
     Nor does a volume that no deploy has mounted yet: it holds nothing.
   - Writing over data that is there: a restore, an import, a copy from Railway, a rebuild and its
     rollback, filling a bucket's gaps from its backup as it is. Into an empty database they do not wait.
   - A shell in a database's container, and SQL that writes; also what would run a command there by itself:
     its image, its start, health and pre-deploy commands, and variables a program loads code from, the
     project's shared ones too.
   - Opening a database to the internet, or an address that only the team could open, also by giving the
     service a second address.
   - Keeping less of a database's backups, or a longer time between them; also by discarding the change that
     turned point-in-time recovery on.
   - Copying settings from another environment that would do one of these to a database here. The question
     names every database it changes, and the yes is good only for what was looked at: a source that changed
     in between is a new question.
   - Letting others in, who could then say yes for it: an invitation, a higher role, moving a project to a
     workspace where others can do more with it, running a stranger's pull request.

   Nothing in a preview waits, except opening it. Emptying Recently Deleted is a person's alone (ADR
   0100): there a token is refused, not asked about.
3. **One gate, and a decision beside every route.** Every declared route passes `declaredHandler`; the
   terminal passes the same function. Each route that changes something says in the route table either how
   it asks (`Ask`) or why it never does (`NoAsk`). A test fails when one says neither, and another calls
   every asking route with a token and expects to be held.
4. **The held call answers `409`** with the code `needs_approval` and the question. The same call,
   repeated, passes **once** after the yes. The yes is bound to the token, the method, the address with its
   query and a hash of the body: one changed character is a new question. In a database one yes covers that
   database and that token for an hour, because a session of forty statements must not be forty questions.
5. **The server writes the question** from what it measures at that moment: the size, the tables, which
   services use it, the last tested backup. Nothing in it comes from the caller except its name, which is
   shown and never trusted. What cannot be measured is said to be unknown.
6. **A person answers**, with a session or a paired app and the role the action needs: never a token. The
   question is a row in the one list of what needs someone, a push to the person's phones (one at a time,
   however many wait), and a page of its own at `/approve/:id` with two buttons.
7. **The one who asks waits.** The command line and the MCP server hold on and go on by themselves. A
   question without an answer ends after ten minutes; what was refused stays refused for ten minutes
   without asking again, for every token of that person. A person has at most 20 questions waiting, and 60
   in an hour. Questions outlive their token, so revoking it and making another starts none of this again.
8. **It fails closed.** A question that cannot be made (the database behind Servera does not answer) is
   an error, not a pass. Questions live in the database, so a restart of Servera loses none.
9. **The activity log names the token and the agent** for everything they do, and each question with
   its answer.
10. **Signing the command line in** can be for an agent on one project: that token sees only this project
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

## Consequences

- A script with a new token that restores over a database every night needs a person to turn the question
  off for it, once.
- An older command line shows the question as an error and works when the command is run again.
- Every new route needs a decision; the test names the ones without.
- A yes is used up by its call, also when the call then fails: the next try asks again.
- `servera connect` and the MCP server's writing database tools ask once an hour for each database. Its
  reading ones now use the read-only query (ADR 0042) instead of a terminal, and never ask.
- It is not a wall around the data. An agent that ships code, or that has a database's `DATABASE_URL`,
  can do inside the app what the app can do; one that drives the person's browser acts as the person. The
  guide says so.
