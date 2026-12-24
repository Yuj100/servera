# 0119. A login that can only read

- **Status:** Accepted
- **Date:** 2026-12-24

## Context

A query in the database browser is read-only unless **Allow Writes** is on, and read-only is all a
project's members have. So is what the MCP tools ask a database. "Read-only" has to mean
that a query reads the database's data and catalogues and does nothing else. A database can do much
more than that in a statement that only reads: work with files, call functions that act, change the
server. Which text leads there is known fully only to the database, and differs by version, by
extension and by the functions people write. Whoever decides it from the text has to read SQL and
JavaScript exactly as the database and its client do, forever.

Every database but Valkey has rights of its own, which hold whatever a query looks like.

## Decision

1. **PostgreSQL, MySQL, MariaDB and MongoDB run a read-only query as `servera_reader`**, a login that
   can only read. Servera's own scripts (Data, Structure, Health, saving rows, backups) and queries with
   Allow Writes run as the database's superuser, as they are Servera's text or an admin's.

   | Database | What the login may do |
   | --- | --- |
   | PostgreSQL | `pg_read_all_data`, `pg_read_all_stats`, `pg_stat_scan_tables`, `BYPASSRLS` |
   | MySQL, MariaDB | `SELECT`, `SHOW VIEW`, `SHOW DATABASES`, `PROCESS`, `REPLICATION CLIENT` (MariaDB: and `SLAVE MONITOR`) everywhere, `EXECUTE` in `sys` |
   | MongoDB | `readAnyDatabase`, `clusterMonitor` |

   Row-level security would leave rows out without a word, so the login passes it. It lacks
   `pg_read_all_settings`: a standby's settings hold the password of replication. It lacks `EXECUTE` on
   a person's own MySQL functions, which run with the rights of who made them.
2. **It is made when it is needed.** The first read-only query after Servera starts makes the login, or
   gives the one that is there its password and rights. When the database does not let it in (restored,
   copied from another, its password changed), it is made again and the query runs once more; the same,
   at most once a minute, when a right is missing. Existing databases need no migration, and no import,
   restore or upgrade has to know of it. A standby takes no login: it is made in the database it follows
   and arrives with replication. A database with a standby gets it before anybody asks, within half a
   minute, as the standby is what people read when the database is down.
3. **Its password is derived from the installation's secret key**, another one for every database. It is
   no variable, is stored nowhere, stays out of PostgreSQL's log and MySQL's binary log, and is the same
   after a restart of the control plane, which may come while a standby's database is down. With a new
   secret key it is another, and the login is made again. In MySQL and MariaDB the login is let in only
   from the container itself.
4. **The transaction stays read-only**, and PostgreSQL's is rolled back at its end. Where a statement
   ends is the database's decision, not the text's: PostgreSQL gets each statement whole, encoded, so its
   client finds nothing in it to interpret, and first opens a cursor for one that holds a semicolon, which
   it does for a single statement only. MySQL and MariaDB prepare such a statement from a value, with the
   same effect. MongoDB's client gets a query as it was checked, without its comments. A PostgreSQL query
   runs with the settings of the database's own user (`ALTER ROLE … SET`), such as its time zone and
   `search_path`, as far as the login may set them.
5. **The checks of the text remain, for what they say.** "DELETE cannot run read-only: turn on Allow
   Writes to run it" is better than a refusal in the database's words, and some things answer whoever
   lacks the right with nothing at all: `LOAD_FILE`, `SHOW TRIGGERS`, and the views of
   `information_schema` that list only what a login owns or may change. A query that asks for those is
   told so, and in PostgreSQL where `pg_catalog` has the same. For MongoDB the check is also a
   boundary: mongosh runs JavaScript in the container, whoever it signs in as (ADR 0072).
6. **Valkey and Redis run only commands that the server marks `readonly`**, looked up for the exact
   subcommand, and a short list that touches no key and only tells something (`INFO`, `PING`,
   `CLIENT ID`). A command is a list of words there, with nothing to misread, and the server holds its
   own read-only scripts and replicas to the same mark. Modules set it too.

## Alternatives considered

- **Only better checks of the text:** no login in anybody's database, but every engine, version and
  extension brings functions nobody listed.
- **`SET ROLE` to a limited role, or dropping rights in the session:** a session that began as the
  superuser can go back.
- **The login's password in a variable or in Servera's database:** one more secret to keep, rotate and
  back up, for something that can be made again in a moment.
- **A random password in memory:** lost with a restart of the control plane, and with it the standby of a
  database that is down.
- **Making the login the owner's member**, so that `information_schema` shows everything: it would have
  the owner's right to write, too.
- **A login for each query, removed after it:** two more writes for every read, and none possible while
  a standby's database is down.
- **An ACL user in Valkey:** ACLs name commands by category, and `@read` leaves out what `INFO`
  tells. An ACL user is also lost at a restart unless the ACL file is configured.

## Consequences

- People see `servera_reader` among their database's users. Removing it does no harm: it is made again.
- A read-only query needs Allow Writes for what needs more than reading: a person's own functions,
  triggers and events (`SHOW TRIGGERS`, `SHOW EVENTS`, `information_schema.triggers`) and the
  list of replicas in MySQL and MariaDB, and `SHOW BINLOG EVENTS` in MySQL; large objects, settings only a superuser sees and
  lists of the server's files (`pg_ls_waldir`) in PostgreSQL; `EXPLAIN` of a statement that writes in all
  three, as planning one takes the right to run it; `PUBLISH` and `CONFIG GET` in Valkey. A foreign table
  needs a user mapping for the login, or for `PUBLIC`.
- In PostgreSQL, constraints, triggers, definitions of views and functions, and grants are read from
  `pg_catalog`, not from `information_schema`.
- The database's own user has to be able to make the login: a superuser in PostgreSQL, as Servera's
  databases have. Where it is one no more, or MySQL runs with `super_read_only`, a read-only query says
  why there is no login, unless there is one from before.
- In PostgreSQL functions stay callable: they run with the login's rights in a read-only transaction,
  and one that is `SECURITY DEFINER` with its owner's. An extension that opens connections of its own
  (`dblink`, `http`) is limited by what the extension asks for, and functions somebody wrote in an
  untrusted language by what they do. What PostgreSQL lets everyone do without writing data stays
  possible: an advisory lock, or a message in the WAL (`pg_logical_emit_message`).
- The login cannot use the connections PostgreSQL and MySQL keep for superusers, so a read-only query
  fails when all others are taken. Health still answers.
- `TestReadOnlyOnRealDatabases` runs the oldest and the newest release of each engine, with queries that
  must work and rights that must be missing. A new major version is added there first.
