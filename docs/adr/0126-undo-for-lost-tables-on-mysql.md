# 0126. Undo for lost tables on MySQL and MariaDB

- **Status:** Accepted
- **Date:** 2026-12-24
- **Builds on:** [0107 Undo for dropped tables](0107-undo-for-dropped-tables.md), [0036 MySQL point-in-time recovery](0036-mysql-point-in-time-recovery.md)

## Context

ADR 0107 notices that tables disappeared from a Postgres database, opens them again in a copy from right
before, and brings them back. MySQL and MariaDB databases have the other half already: a dump every day and
the binary log copied every minute (ADR 0036). What a loss is, the list, the copy, the buttons, the CLI and
the agents' tools are the same for both. Three things are not: what the server's own lists tell, what its log
holds, and that MySQL commits before and after every statement that changes a table's definition.

## Decision

1. **One feature, a second way to ask.** The rules, the states and the API of ADR 0107 stay as they are.
   Each step asks the engine and goes one of two ways. What is done for Postgres does not change.
2. **InnoDB's own numbers.** Every table has a number in InnoDB's lists, which stays with a rename and changes
   with a `TRUNCATE` or a rebuild, as the file number does in Postgres. The lists are read without opening a
   table. A partitioned table has none of its own: it is known by its partitions, and keeps the number it went
   by while one of them is still there. The statistics start at zero when a server starts, and can stop at a wrong
   number after a load or a large `DELETE`. So a table that seems empty, nearly empty, or to have fewer rows than it
   had is looked into: up to 1,001 rows, for no longer than five seconds, and waiting no longer than a second
   for a lock. One that does not answer is not empty. The lists have the
   names of files (`my@002dapp`). MySQL 8 no longer decodes them, so Servera does, with MariaDB's table.
3. **The binary log says when, and whether.** The agent reads the copied log from where the last good look was
   to the first `DROP`, `TRUNCATE`, `CREATE OR REPLACE` or `DROP DATABASE` that names a lost table, and to the
   transaction that deleted most of its rows. A table that is there without its rows is a loss only when the log
   shows that a statement or a single transaction took them; that is what tells it from a queue. So a log that
   cannot be read is tried again each minute, for five minutes, before anything is decided without it. A renamed table is
   followed: one that was only renamed, rebuilt or given another engine is no loss, and one that was dropped under
   its new name is opened as it was before the renaming.
4. **Rows that go by `ON DELETE CASCADE` are found through the keys.** InnoDB deletes them by itself, and MySQL
   before 9.6 and MariaDB do not log it. An emptied table of which the log deletes nothing went with the
   transaction that deleted most of a table above it. When the rows above went one by one, so did these: a queue.
5. **The copy stops at the position, not the second.** Up to now a recovery went to a second, and rows committed
   in the same second as the `DROP` were not in it. The replay now takes the file and the position where the
   transaction begins. An older agent does not know them and stops at the second before.
6. **Made beside, then renamed.** MySQL cannot take a `CREATE TABLE` back. So the tables are made, filled and
   counted against the copy in a schema of their own, `servera_back_1`, and take their place with one
   `RENAME TABLE`, which moves all of them or none. Up to there nothing in the live database has changed. Foreign
   keys to tables that stayed are added right before it: one that is there earlier keeps the app from deleting
   rows for as long as the copying takes.
   Tables that are there and empty are filled after it, in one transaction that holds their locks and looks
   again whether they are empty. Triggers follow, and are named when one cannot be made. How far it came is
   written down in that schema by the `RENAME` and by the transaction themselves. When an attempt does not end
   well, that is read, and nothing is guessed from what the tables hold: the app may have made one again meanwhile.
   What an attempt left is dropped only when the schema is empty or has the table this is written down in. Another
   one with that name is somebody's, and stops the attempt.
7. **A whole database comes back whole.** When nothing the copy has is left, as after `DROP DATABASE`, its views,
   procedures, functions and events come back too, and the database's own character set.

## Alternatives considered

- **Creating the tables in place and dropping them again when something fails.** A `DROP` in the live database is
  the one thing this feature should never do.
- **`ALTER TABLE … IMPORT TABLESPACE`.** Fast for large tables, but the files have to be moved between two
  containers and the versions have to match.
- **`information_schema.tables` instead of InnoDB's lists.** It has no number, so a rename looks like a loss, and
  its row counts are cached for a day on MySQL.
- **Counting the rows of every table.** It reads all the data once a minute.

## Consequences

- It works for InnoDB tables on MySQL 8.0 and later and on MariaDB, where point-in-time recovery is on. A copy can
  be made for as long as the dump before the loss is kept.
- It is not all or nothing in every case, as it is on Postgres: when the server fails between the rename and the
  fill, the tables that were gone are back and the empty ones are still empty. What is back and what is not is
  said, and trying again does the rest.
- For a moment after the rename the tables are there without their triggers.
- A table with an `INSERT` trigger that is there and empty is not filled: the trigger would run for every row.
- When the log is compressed or encrypted, or the server's agent is older than this, it cannot be read: the time
  is "around", and tables whose rows were deleted are not noticed.
- The rows go through `mysqldump`, which writes `FLOAT` with six digits. The daily backup has the same limit. It is
  said when tables with such columns are back.
- A table that is filled is written twice, and all that is written goes into the binary log, which is copied: room
  for six times its size is asked for, and for three times that of a table that is made again.
- `TestUndoOnMySQL` and the other tests whose names end in `OnMySQL` run all of it against two real servers when
  `SERVERA_TEST_MYSQL` names them. They pass on MySQL 8.0, 8.4, 9.6 and 9.7 and on MariaDB 10.4, 10.11, 11.4, 11.8
  and 12.3.
- The tests have no agent. `scripts/undo-tables-mysql-test.sh` runs against the dev stack, where one replays the log
  up to the position: a row written right before the `DROP` is in the copy, the one right after it is not. It passes
  on every version Servera offers: MySQL 8.4 and 9.7, MariaDB 10.11, 11.4, 11.8 and 12.3.
