# 0107. Undo for dropped tables

- **Status:** Accepted
- **Date:** 2026-12-22
- **Builds on:** [0007 Data durability](0007-data-durability.md), [0047](0047-wal-archive-size-and-pitr-setting.md) (the recovery window), [0101](0101-one-state-one-list.md) (the one list)

## Context

A deleted service can be put back (ADR 0100). The disaster people really have is not that one. It is
SQL: a `DROP SCHEMA public CASCADE` in the wrong window, a migration tool pointed at production, a
`TRUNCATE`. Servera can already return a Postgres database to any second of the last week, beside the
running one. In practice that was of little use, for two reasons: nobody noticed until a customer did,
and then nobody knew which second to ask for. The night's restore began with an hour of archaeology.

## Decision

1. **Look, and never touch.** Once a minute Servera asks each running Postgres database with
   point-in-time recovery for a list of its tables: names, file numbers, sizes, the row counts of the
   statistics. It reads the catalog over the connection it already uses, installs nothing, writes nothing
   and opens no table, so it takes no lock on one. A round that fails or is cut short proves nothing
   and is thrown away.
2. **A loss is what two rounds in a row agree on.** Tables with rows that are gone, by name and by
   number, or that are there without them. A table swapped for another of its name with about as many
   rows, a renamed table or schema, partitions and dated tables that rotate, tables of an extension,
   temporary and unlogged ones, and those that lived for less than an hour beside older ones are not
   losses. Rows deleted from a table that stays are one only when a single transaction took them all: that
   is what tells `DELETE FROM users` from a queue that ran empty. A reset that seeds leaves tables with some
   rows: when every table of a schema was made anew and they have fewer than before, one transaction that
   took them all, or less than a tenth of the rows left, is a loss too.
3. **The write-ahead log says when.** The commit that drops or truncates a table names the files it
   removes. After the second round Servera looks that commit up in the segments of the last minutes,
   with the `pg_waldump` of the database's own image. The copy is then recovered to the byte before it:
   everything committed until then is in it. Commits within ten seconds of each other are one event; what
   went at another time is a loss of its own, with a copy of its own moment, because a copy from before the
   first would lack what was written until the second. When the log does not say, the last round that saw
   the tables is used, and the words say so.
4. **One alarm for each loss, with its button.** One row in the list, one notification. It ends when a copy
   was made and looked at, when the tables are back, or when a person says that it was meant (never an API
   token: whatever dropped them could say so itself). It is only a line in the Activity Log when that is
   certain: the commit lies inside a deploy of a service that uses the database, nothing else was going on,
   and it dropped one or two tables while others stayed; or people have said twice in a month that these
   tables, with no more rows in them, are meant to go. That tables came back once excuses nothing.
5. **Three ways on from the copy**: look at it, connect a service to it, or bring the tables back into
   the live database. Bringing back is new. It creates what is missing (the tables, and what went with
   them or is needed by them: keys of other tables, views, types, sequences) and fills tables that are there
   and empty. A table that has rows is never touched. Everything happens in one transaction per
   database, the rows are counted on both sides before it commits, and a failure leaves the database as it
   was. An attempt that is cut off (an agent or Servera that stops) is over only when its container is
   ended, what it left is removed and the database was asked what it has: "nothing was changed" is read
   there, not assumed.
6. **Room is measured first**, for the copy and for bringing back, and what is missing is said in a
   sentence instead of failing half way.
7. **Nothing beside what exists.** The copy is a restore to a moment as a person would ask for it, connecting
   a service to it is **Use This One**, and the first base backup is the one every new database gets in its
   first minutes. What is new is knowing the moment, and the way of the tables back.
8. **An agent may see a loss and make a copy.** Connecting production to the copy and bringing tables
   back are for when a person has said so; the tools say that.

## Alternatives considered

- *An event trigger or an extension in the database.* It would know at once and who. It would also be
  code of ours inside every production database, in the way of every dump and upgrade, and gone with the
  schema it is meant to protect.
- *Logical replication of the catalog changes.* A slot that is not read fills the disk of the database it
  watches.
- *Refusing the drop.* Migrations drop tables every day, and a platform that argues with SQL is one
  people work around.
- *Restoring in place.* It loses everything written since, in every other table. What people want back is
  the tables.
- *A shorter round.* Twenty seconds would notice a little sooner. Two rounds a minute apart are what
  keeps slow swaps from being alarms, and the log gives the exact moment either way.

## Consequences

- What is not seen is said in the guide: a wrong `UPDATE`, some deleted rows, a dropped column, a table
  that lived for less than two rounds, databases without point-in-time recovery, and other engines.
- One small query per database and minute. Only the last list is kept, with the one in doubt after it.
- A database that runs and cannot be asked for half an hour is on the list of what needs somebody: an eye
  that is shut must not look like a quiet night.
- Recovery can be told a position in the log instead of a time, and copies the archive only up to it.
- `data_losses` keeps the names of tables and approximate row counts, never rows.
