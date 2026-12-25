# 0035. Backups of app volumes

- **Status:** Accepted
- **Date:** 2026-12-10

## Context

Databases are backed up every day by default, copied off-site and restorable in place. An app's own
volume (uploads, an n8n or Gitea data directory, a SQLite file) was not backed up at all: losing the
server lost it. The servers have no filesystem snapshots (no LVM or ZFS is assumed), so a backup has
to read the files while the app may be writing them.

## Decision

1. **A volume backup is a compressed tar of the volume**, made by a helper container that mounts the
   volume read-only and runs the agent's own archiver, streamed to the agent and stored like a
   database dump: a local file named by the backup's id, its SHA-256, and an encrypted off-site copy
   when a target is configured. The same `backups` table holds it (`kind = 'volume'`), with the same
   schedules, retention (more than one a day thinned after two days to one a day), off-site retries
   and pruning.
2. **Consistency is chosen per volume.** *While running* (the default) copies the files while the app
   runs, and notes every file that changed while it was read; the backup says so ("2 files changed
   while copied: data/app.db") so the person knows to switch. *Pause the app* freezes its containers
   (`docker pause`) for the copy: every file is as it was at one moment, at the cost of requests
   waiting for that time. SQLite and other single-file databases want the pause; uploads do not.
3. **Restore replaces the volume's contents.** A backup of the current contents is taken first (as for
   databases), the service's containers on that server are stopped, the volume is emptied and the
   backup extracted, owners and modes kept, then the containers start again. The archive's checksum
   is verified first, from the local file or the off-site copy.
   *Amended:* the backup is unpacked beside the files, inside the volume, and takes their place when
   it is whole: emptied first, a volume was left empty or half filled by a restore that was cut off.
   It costs the room of both for that time, which is checked before the app stops.
   *Amended:* the archive begins with the volume's own folder (`./`), whose owner and mode come back too: in a
   new volume it is root's, and a program that is not root could make no file. An archive without it, from before,
   leaves the folder as it is. One that says root does not take the folder from another owner: that is a volume
   that was moved before moves kept it.
   *Amended:* the helper container carries a label with what waits for it, so an agent that is stopped or
   killed meanwhile, or a power cut, leaves no app paused or stopped: the next agent ends the exchange of
   the files (all of the backup, or what was there), then starts the app. The app has no restart policy
   while it is stopped, as Docker would start it before that. A restore whose request breaks off while the
   agent goes on, as when Servera restarts, ends the same way. Until then nothing starts on the volume, a
   deploy neither, and the next backup or restore of it waits.
4. **On by default for new volumes, daily, kept 7 days.** Existing volumes stay off until turned on,
   so an upgrade does not suddenly fill a disk with copies of large volumes; their sheet says that
   they are not backed up, with the button to start. Databases keep their own backups (dumps and base
   backups), never a volume tar of a running database.
5. **The archiver refuses what a tar cannot carry back safely:** only regular files, directories and
   symlinks are archived (sockets, devices and FIFOs are skipped and counted), names are written
   relative to the volume, and extraction refuses absolute paths and `..` so a crafted archive cannot
   write outside the volume.

## Alternatives considered

- **Filesystem snapshots (LVM, ZFS, btrfs):** consistent and instant, but they depend on how the
  server's disk was set up, which Servera does not control. Possible later where available.
- **restic or borg:** deduplicated and incremental, a real gain for large volumes, but another
  repository format and key next to the one Servera already has for backups. Revisit when volumes
  outgrow full copies.
- **Always pausing:** simplest to reason about, but a nightly pause of a busy app is an outage nobody
  asked for.

## Consequences

- A backup is a full copy each time: a 20 GB volume kept 7 days uses about 7 × its compressed size.
  The volume sheet shows the backups' sizes.
- `scripts/volume-backup-test.sh` covers a backup while running and paused, a file changed during the
  copy, the off-site copy, a restore, and the archive's path checks.
