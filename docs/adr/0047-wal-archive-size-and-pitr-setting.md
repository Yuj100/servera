# 0047. The WAL archive's size, and point-in-time recovery as a setting

- **Status:** Accepted
- **Date:** 2026-12-12

## Context

Every Postgres service archives its WAL for point-in-time recovery ([ADR 0007](0007-data-durability.md),
layer 6). The database is started with `archive_timeout=60`, so that at most a minute of writes is
missing from the archive. When the timeout closes a segment early, Postgres still archives a whole
16 MB file. A database that is written to at least once a minute, however little, therefore adds a
16 MB file every minute: 24 GB a day. The archive is kept for the backup retention plus a day (15
days by default), so such a database can grow its archive to about 360 GB.

On a staging installation, a 164 MB database had a 72 GB archive after three days. The disk would
have been full the next day, taking every service on the server down with it. Every installation
with a busy Postgres has the same problem.

The segments are almost empty: one compresses from 16 MB to about 75 KB with `gzip -1`.

Point-in-time recovery was also always on. A preview environment's database (ADR 0041) or a test
project's archives WAL as carefully as production does, and nobody can turn it off.

## Decision

1. **Archived segments are compressed.** The agent compresses every complete segment in the archive
   with `gzip -1` when it ships WAL, before uploading it, so off-site copies are compressed too. A
   segment is complete once its file is older than a minute (`archive_command` copies a segment in
   a few milliseconds). The compressed file is written beside the segment and renamed into place,
   so a reader never sees half of it. `archive_command` stays a plain copy, so running databases
   need no restart: the next agent compresses their archives.
2. **Readers take both forms.** Point-in-time recovery, the standby's archive (ADR 0032) and pruning
   accept `<segment>` and `<segment>.gz`. Recovery decompresses into its own directory before
   Postgres reads it, so `restore_command` is unchanged.
3. **Point-in-time recovery is a setting** of a Postgres service (`backup.pitr`), on by default. It
   is off by default in preview environments. Turning it off removes the archiving options from
   the database's start command on its next deploy and then deletes the archive. This follows
   managed databases: on Amazon RDS, a retention of 0 days turns point-in-time recovery off and
   deletes its logs. There is no separate "clear the archive" action, because emptying it without
   turning it off would leave a recovery window that says it reaches back further than it does.
4. **The recovery window is its own setting** (`backup.pitrDays`, 7 days by default, 1 to 30), apart
   from how long backups are kept. The agent keeps the WAL from the newest base backup taken before
   the window's start onwards, so every time inside the window can be recovered, and deletes the
   rest. The window shown as "earliest" is that base backup's time. Shortening the window frees the
   space on the next shipping round.
5. **The archive's size is visible.** The agent reports the archive's size, and the Backups tab
   shows it with the recovery window.

## Alternatives considered

- **A longer `archive_timeout`** (5 or 15 minutes): fewer files, but a server lost between two
  archives loses more writes, and a busy database fills whole segments anyway. Compression solves
  the size without weakening the guarantee.
- **Compressing in `archive_command`** (`gzip < %p > …`): every existing database would need a
  restart to pick it up, and a half-written file would carry the segment's name. Compressing in the
  shipper reaches running databases on their next agent.
- **`wal_compression`**: compresses full-page images inside WAL records, not the unused end of a
  segment that a timeout closes.
- **WAL-G or pgBackRest**: both compress and keep retention by base backup, but they replace the
  archiving and recovery this ADR keeps (ADR 0007's implementation note). They remain options for
  very large databases.

## Consequences

- An archive takes about a two-hundredth of its former space; a database written to every minute
  needs about 110 MB a day instead of 24 GB.
- A server needs a current agent before point-in-time recovery can read a compressed archive.
  Upgrading Servera upgrades the control plane's server; other servers need **Upgrade Servers**.
- Turning point-in-time recovery off restarts the database (its next deploy) and deletes its
  archive; the dashboard says both before it does.
- Base backups are taken only while point-in-time recovery is on; daily logical backups are not
  affected.

## Amendment (2026-12-18): the off-site copy keeps the same window

Points 3 and 4 pruned and deleted only the archive on the database's server. The WAL shipped
off-site under `wal/<environment>/<service>` was never deleted: not when it left the recovery
window, and not when point-in-time recovery was turned off. A database written to every minute
added about 110 MB a day to off-site storage without end, and the guide's promise that WAL is kept
"for the recovery window" held only on the server.

- **Window.** When the agent prunes the local archive by the window, it deletes the off-site WAL
  directly under the database's prefix whose name sorts before the same start segment (the newest
  base backup before the window's start). History files stay; they are small and recovery to a
  later timeline needs them. A round deletes at most 2000 files, so an archive kept forever before
  this change is caught up over a few rounds. The agent lists off-site storage only when that start
  segment moves (about once a day) or after it starts, since listing costs a request per thousand
  files.
- **Turn Off.** Clearing the archive also deletes everything under the database's off-site WAL
  prefix, every cluster's. Until that succeeds the archive is not recorded as empty, and the next
  round tries again. After it starts, the server does this once for every database already off, so
  a database turned off before this amendment loses its off-site copy too.
- **Rebuilds.** A rebuilt database ships to a folder below its prefix, one per cluster. The agent
  prunes only the folder it ships to; the server deletes a former cluster's WAL (the files directly
  under its prefix) once neither the window's earliest time nor any switch or Roll Back since then
  used it, and no unfinished rebuild can still roll back to it. Recovery reads only the files directly under the chosen cluster's prefix, so another
  cluster's WAL, whose segment names can repeat, is never mixed in.

Pruning by the window runs in the agent, so a server prunes its databases' off-site WAL once it has
a current agent (**Upgrade Servers**); its first round after that catches up on what accumulated
before. The Turn Off and former-cluster deletions run on the control plane.

The deletion is in off-site storage and cannot be undone. It follows the same rule the local archive
has followed since this ADR: what no time inside the window needs. Restores to a time outside the
window were already refused.

## Amendment (2026-12-22): recovery reads the archive as it is kept

Point 2 decompressed the WAL into the new database's volume before Postgres read it, and always all of
it: the whole window, from the archive and from off-site storage. A week of a database written to every
minute is about 770 MB compressed and 160 GB as plain segments, so a restore could fill the disk, and what
it had copied was never deleted. It also failed when the off-site storage did not answer, although the
server held everything.

- **What is copied.** Only the WAL from the base backup's start on, compressed as it is.
  `restore_command` decompresses one segment at a time.
- **From where.** From the running database's archive. Off-site storage is read only for what is
  missing or damaged there, or when the database does not run. Every compressed file is tested when it
  arrives: replay would take a damaged one for the end of the archive.
- **While it replays,** `hot_standby` is off: nobody reads a database that is not yet as it was at the
  chosen time.
- **When it has ended,** `recovery_end_command` removes the recovery's settings and the copied WAL. A
  standby, or another recovery, that starts from this database's files would stop at the same time
  otherwise. Databases that an earlier version restored are cleaned up on the next shipping round, and
  a standby made from one leaves those settings out.
- **What is missing everywhere** is said: the restore ends at the last transaction before the gap and
  reports its time, and a new base backup starts after it.
- **The window is checked.** The "earliest" of point 4 was worked out from the base backups alone. On every
  shipping round the agent now looks for segments that are missing after the oldest base backup, counts
  what off-site storage holds of them (listed at most once an hour while something is missing), and
  reports since when the archive is whole. Base backups from before that are not used: "earliest" moves
  to the first one after the gap, and one is made if there is none.
