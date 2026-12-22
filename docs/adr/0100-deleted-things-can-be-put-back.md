# 0100. Deleted things can be put back

- **Status:** Accepted
- **Date:** 2026-12-22
- **Supersedes in part:** [0039 Removing the data of deleted volumes](0039-removing-deleted-volumes.md) (the day of grace for what a person deletes, and "there is no restore button")

## Context

Deleting asked for a typed name and then could not be undone. That was written for a person reading
a dialog. Today many deletions are not made by one: an agent holding a token runs `servera delete`,
passes the name it was asked to type, and does so in seconds. The incidents people tell each other
about are of that kind: a wrong environment, a "cleanup" that took the production database.

ADR 0039 kept a deleted volume's data for a day and said a button would be a half measure, because
the settings were gone. They are not: every row of a service (its configuration in each
environment, its variables, its deployments) stays in the database, marked deleted. What was really
lost was small: the domains and ports, which are removed so that others can take them, and the
knowledge of what belonged to one deletion.

A typed name is also a poor guard. It costs a careful person time on every delete and stops nobody
who has decided, rightly or not. A way back protects from every mistake, including the ones nobody
noticed for a day.

## Decision

1. **A deletion is a record of its own.** Deleting a project, an environment, a service or a volume
   writes one row in `deletions`: who, when, what, and what cannot stay in place (its domains, its
   TCP proxies, which deployments were live). Everything it marked deleted carries its id, so what
   was already deleted before stays deleted when a project comes back.
2. **It is kept for a week**, `SERVERA_KEEP_DELETED` (168h): the data stays on its server and the
   last three images of each service stay too. `0` keeps nothing, and the dashboard then asks for the
   typed name again.
3. **Putting back is one transaction, all or nothing.** The rows come alive, the domains and ports
   return, and what was live starts again from the same image, databases first. Nothing existing is
   overwritten: a name another service has taken since, a volume whose server is gone, a bucket's
   revoked keys are left as they are and said in a note.
4. **Whoever may delete a thing may put it back**, with a token too: an agent can undo its own
   mistake.
5. **Only a person deletes for good.** "Delete for Good" asks for a dashboard session or a paired
   app; an API token gets 403. A week cannot be cut short by whoever caused the need for it.
6. **The typed name goes** where there is a way back. The dialog says until when instead, and the
   message after a delete carries **Put Back**. When something is deleted by someone else, or with a
   token, every open dashboard says so, with the same button, on the list of projects and in the
   project it was in: elsewhere it would be about something the person is not looking at.
7. **Previews and standbys are not recorded.** They are copies made to be thrown away; their data
   keeps ADR 0039's day.

## Alternatives considered

- *Ask harder* (two names, a delay). It slows every delete and helps only with the mistakes made
  slowly.
- *Restore from the last backup.* It loses what came after the backup, brings back a database and not
  the service around it, and an app's volume often has none.
- *Keep the domains reserved for the week.* A name deleted from one service is often wanted at once
  for another; that is why it was deleted.

## Consequences

- Disk space comes back after a week instead of a day. Recently Deleted shows what each thing holds,
  and Delete for Good frees it within the hour.
- A deleted database is stopped and complete, so putting it back is faster than any restore and loses
  nothing.
- What was deleted before this version cannot be put back; its data goes after a day, as it did.
