# When tables disappear

A `DROP SCHEMA` in the wrong window, a migration tool pointed at production, a `TRUNCATE`: Servera
notices within about two minutes, says so once, and opens the tables again as they were right before.

It works by itself for every Postgres, MySQL and MariaDB database with point-in-time recovery
([Postgres](backups.md#point-in-time-recovery-postgres),
[MySQL and MariaDB](backups.md#point-in-time-recovery-mysql-and-mariadb)), which is on unless you turned it
off. Nothing is installed in your database, and nothing is written to it.

## What you see

One row in [the list](needs.md), one [notification](alerts.md) that names the project, one push, and the
line on the database's card in the project. The row leads to the database's Overview, which says it too,
with the button:

> **14 tables disappeared from postgres at 14:02**
> users, orders, payments and 11 more, about 104,000 rows. A deploy of api was running.

**Open Them Again** makes a copy of the database beside it, with everything that was committed until they
went. The live database is not touched. It takes a project admin. If it cannot be done (too little disk space or
memory, no backup from before), the row says why and has no button. How long it takes depends on the size of the database and on how much was
written since last night: about two minutes for a small one.

When the copy is ready, the same button is **Bring Them Back…**: it copies the tables into the live
database. It asks first, and says how many are created, how many are filled and which are left alone. It is
all or nothing, the rows are counted on both sides, and a table that has rows is never touched.

The copy is a database like any other, with a page of its own (⋯ → **Open the Copy**). You can look at its
Data and take what you need, bring the tables back from there, or have your apps
[use this one](backups.md#the-apps-that-use-a-restored-database) when everything written since then can go.
It stays until you delete it: once the tables are back, its page and the message that says so offer that
(**Delete…**), and no longer to have your apps use it, which would lose what was written since.

When it was meant, choose ⋯ → **Not a Loss**. Only a person can, never an API token. Say it twice within a
month of the same tables, a database that a test makes anew every night, and the next time is a line in the
activity. The row leaves too when somebody has looked at the copy, when an app uses it, or when the rows are
there again within a day. The copy's page keeps **Bring Them Back…** until they are.

Tables that go at different times are a row each, and a copy each: every one is opened as it was right before
it went.

```bash
servera db missing                # what disappeared, when, what else happened then, and what became of it
servera db reopen <ID>            # opens it again in a copy, and waits for it
servera db bring-back --dry-run   # what would be created, filled and left alone
servera db bring-back             # asks first
```

Agents have `list-missing-tables`, `reopen-missing-tables` and `bring-tables-back`. They may look and make
a copy on their own; the last one is for when you have said so ([MCP](mcp.md)).

## Who did it

Servera says what it knows of that minute: a query or a shell opened through Servera, and by whom or with
which API token, an import, a deploy of an app that uses the database, and whether that was running or had just
finished. It does not know who else was connected to the database.

## The time

The second comes from the database's own log (Postgres's write-ahead log, MySQL's binary log): the copy goes up to the last commit before the
one that took the tables. Tables that a script drops within seconds of each other are opened together, as they
were before the first of them; the copy says from which second on rows are not in it. When the log does not say
the time, the copy goes up to the last look that still saw all of them, a minute or two earlier, and the time is
given as "around". On MySQL and MariaDB a log that cannot be read is tried again for five minutes first, so the
notice can come that much later.

## What is no loss

- a table replaced by another of its name that has rows, as dbt, `CREATE TABLE AS` and `pg_repack` do; one that
  was replaced three times or more may be empty today
- a renamed table or schema
- partitions, and tables with a date in their name, whose oldest go
- temporary and unlogged tables, tables without rows, and tables that lived for less than an hour beside
  older ones
- a queue that ran empty
- one or two tables that a deploy's migration dropped while others stayed: a line in the
  [Activity Log](workspaces.md#activity-log).
  `servera db missing` lists them, and `servera db reopen <ID>` opens them again too

## What it does not see

- rows changed by a wrong `UPDATE`, and rows deleted while others stayed
- columns that were dropped
- a table with fewer than ten rows that was emptied and is still there
- one table made anew with fewer rows, while the others stayed
- tables that came and went between two looks, a minute apart
- databases of [pull request previews](previews.md), without point-in-time recovery, and MongoDB, Redis and
  Valkey
- on MySQL and MariaDB: tables that are not InnoDB, and MySQL before 8.0; and with a binary log that is not in
  `ROW` format, rows that one `DELETE` takes from several tables

For all of these [point-in-time recovery](backups.md#restoring) works as before, with a time you choose. A
database's first backup is taken in its first minutes; what was dropped before that cannot be opened again.

## What to know before bringing tables back

- What belongs to them comes too: indexes, keys, sequences, triggers, rights, and the views and types that
  went with them.
- If your app made a table again and wrote to it, it has rows and is left alone. Take what you need from the
  copy.
- Writes to a table that is being filled wait until it is done. So do writes to a table that stayed and gets
  its key to one of them back.
- That key is checked. If rows were written since then that it does not allow, it holds for new rows only, and
  you are told.

## MySQL and MariaDB

The buttons, commands and rules are the same. What differs:

- A MariaDB database made before point-in-time recovery came has to have it
  [turned on](backups.md#point-in-time-recovery-mysql-and-mariadb).
- The tables are made and counted in a database of their own, `servera_back_1`, and take their place all at
  once. Tables that are there and empty are filled right after. If the server fails between the two, you are told
  what is back and what is not, and **Bring Them Back…** does the rest. A database of yours that has this name is
  left alone, and nothing is brought back until you rename it.
- Triggers are made after the tables are back. One that cannot be made is named, and so are rows that point to
  others that are gone.
- An empty table with a trigger on `INSERT` is left alone: the trigger would run for every row.
- After a `DROP DATABASE` its views, procedures, functions and events come back too.
- The copy can be made for as long as the daily backup from before the loss is kept (14 days unless you changed
  it).
- If you compress or encrypt the binary log, the time is given as "around", and tables whose rows were deleted are
  not noticed.
- A table that was renamed first and dropped then is opened under the name it had, as it was before the renaming.
- `FLOAT` values come back with six digits, as from every dump of MySQL. The copy can have more, for rows
  written since the last daily backup: look there before you delete it if the rest matters to you.

The reasons: [ADR 0107](../adr/0107-undo-for-dropped-tables.md), and
[ADR 0126](../adr/0126-undo-for-lost-tables-on-mysql.md) for MySQL and MariaDB.
