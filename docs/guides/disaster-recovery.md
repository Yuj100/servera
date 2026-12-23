# Disaster recovery

This runbook brings a Servera installation back on a **new server** after the old one is lost.
Practice it once before you need it. If the old server still runs, you do not need it: Servera can
[move to another server](servers.md#moving-servera-to-another-server) by itself.

With several servers, "the server" here is the one Servera itself runs on. The others keep running
their services while it is away.

## What you must have kept outside the server

| Item | Where it comes from | Why |
|---|---|---|
| `/opt/servera/.env` of the server Servera runs on (at least `SERVERA_SECRET_KEY`); save it again after Servera [moved](servers.md#after-the-move) | the installer created it | decrypts every variable in the control-plane database |
| The **recovery key** (`AGE-SECRET-KEY-1…`) | the recovery kit: Settings → Backups → Recovery kit → **Save…** | decrypts the copies elsewhere |
| Access to the storage elsewhere | your Storage Box / S3 account | holds the encrypted copies |

Without `SERVERA_SECRET_KEY`, the configuration can be restored but variable values (passwords, API
keys) cannot be decrypted and must be entered again. Without the recovery key, the copies elsewhere
cannot be decrypted at all.

## What the storage holds

```
<prefix>/control-plane/<time>-<id>.dump.age            control-plane database (daily, 14 kept)
<prefix>/backups/<environment>/<service>/<file>.age     database backups (logical and base)
<prefix>/wal/<environment>/<service>/<segment>.age      Postgres WAL for point-in-time recovery
```

## Steps

1. **Provision** a new Ubuntu server and point DNS at it (dashboard and wildcard app domain).
2. **Install Servera** with the same domains ([installation](installation.md)). Do not open the dashboard yet.
3. **Restore the secrets:** replace the new `/opt/servera/.env` values `SERVERA_SECRET_KEY`,
   `SERVERA_NODE_NAME` and `SERVERA_NODE_TOKEN` with the saved ones (keep the new
   `SERVERA_DB_PASSWORD`). The name and the token belong together: take both from the same file.
4. **Restore the control-plane database** (newest dump):
   ```bash
   # on your laptop or the new server, with age installed
   age -d -i recovery-key.txt -o control-plane.dump <time>-<id>.dump.age
   cd /opt/servera
   docker compose stop servera-server servera-agent
   docker exec -i servera-db pg_restore -U servera -d servera --clean --if-exists --no-owner < control-plane.dump
   docker compose up -d
   ```
   If the backup is from before Servera moved to another server, one more command is needed:
   [see below](#after-restoring-a-backup-from-before-a-move).
5. **Sign in** with your old account. Projects, services, variables and domains are back; the server
   shows under the name the old one had. Services have no running deployment yet.
6. **Restore each database** into a new one: open it → Backups → **Restore…**, choose the last moment (or
   a known-good one). Servera reads the backup and the log from elsewhere. A MongoDB is started empty
   first; then **Restore…** puts its newest backup back.
7. **Restore each bucket**: open it → **Restore**. The bucket is created again with the same name
   and a new key, its objects come back from the copy elsewhere, and the services
   that use it are redeployed with the new key ([buckets](buckets.md)).
8. **Redeploy the apps** (each builds from its last commit). Point app variables at the restored
   databases if their names changed.
9. **Verify**, then remove the empty original database services.

## When Servera moved to another server

Only one copy of an installation is its home. After a
[move](servers.md#moving-servera-to-another-server) the other servers know the new one, and refuse
any copy from before it: a restored backup, or a server brought back from a snapshot. Such a copy
stops by itself and passes visitors on to the newer home, or shows a page that says Servera is
moving when it cannot reach that one. Its log (`docker logs servera-server`) says that Servera runs
on another server now. That is on purpose. When it is the copy you want, make it the home with one
command, on the server it is on:

```bash
docker exec servera-server servera-server home take
```

It answers "This is the installation's home now", and the other servers follow. If buckets do not
answer a few minutes later, run `docker start servera-storage` there. **Never do this
while the other home still runs or may come back:** it stops as soon as it hears of the new one, and
what was done there since is lost.

### After restoring a backup from before a move

Run the command after step 4. When it answers that this copy was the home already, run
`docker restart servera-server` as well. If Servera stops again later, because a server that was
away then has told it of the newer home, run the command once more.

A backup made after the move needs none of this.

### When the old server is lost during a move

- **It only restarted, or its line was cut:** do nothing. Either Servera goes on where it was, or
  the move is carried to its end once the server is back.
- **It is gone, and Servera answers on the new server:** do nothing. The new server finishes the
  move by itself within a few minutes.
- **It is gone for good, and the new server does not take over:** run the command above on the
  **new** server. It has the whole last copy when the old server was lost right at the end. If
  Docker answers there that no container `servera-server` exists, the move had not come that far:
  restore a backup with the steps above.

<a id="replacing-the-installations-secrets"></a>

## Replacing the secrets of the installation

After a lost laptop with a copy of `.env`, a `.env` that went where it should not, or an administrator
who left, give the installation new secrets. Design: [ADR
0116](../adr/0116-replacing-the-installations-secrets.md). On the server Servera runs on:

```bash
sudo /opt/servera/rotate-secrets.sh --check   # can it be done now? changes nothing
sudo /opt/servera/rotate-secrets.sh           # asks first; --yes and --sign-out answer it
```

It replaces `SERVERA_SECRET_KEY`, with everything in Servera's database that is encrypted with it, the
password of that database, the token of this server, the tokens of the object storage and the setup
token. If you want, it signs everyone out of the dashboard and the apps. Your apps and databases keep
running. The dashboard and buckets are away for about a minute, and deploys and backups that run then
are broken off.

If it is cut off, by a restart for one, run it again: it goes on where it stopped. `--sign-out` counts
then too, also when the first run went without it. The end says whether everyone was signed out. It
does not start while an update runs or Servera moves, nor when a value does not open with the present
key, and then says which.

New secrets do not repair what was broken before, and do not wait for it:

- **The object storage does not answer:** it warns before it asks you, and again at the end. The
  secrets are replaced; buckets come back when the storage does (`docker logs servera-storage`).
- **This server's agent does not connect:** the secrets are replaced, and it says so
  (`docker logs servera-agent`).
- **Servera itself does not become healthy** (`docker logs servera-server`): run it again once the
  cause is gone. `.env` and the database go together by then, so an update is possible, and may be what
  helps. Only before that point does `upgrade.sh` refuse, and asks you to run `rotate-secrets.sh` first.

What it leaves to you, and says again at the end:

- **Save `/opt/servera/.env` outside the server again**, in place of the old copy.
- **Change what your apps use** and may have been read: their API keys, and the passwords of databases
  and buckets. Also what others gave Servera, such as a registry's login or the Cloudflare token, where
  it was made.
- **Tokens of other servers and API tokens** stay valid. Servera has only their hashes, so nobody can
  have read them there. If a server's own `.env` was read, **Servers → the server → ⋯ → New Join
  Command…** gives it a new token.
- **A Cloudflare Tunnel has a token of its own**, which is not the Cloudflare token. Whoever has it
  can take visitors in your place, and only a new tunnel ends that: Servera does not notice a token
  that is refreshed at Cloudflare, and its tunnel would stop at the next restart. Give Servera its new
  Cloudflare token first. Your addresses are away while the tunnel changes:
  - Published from the dashboard: **Stop Publishing…**, then **Publish…** again, in Settings → Domains.
  - Installed with `--tunnel`: run `docker stop servera-tunnel` and delete the tunnel `servera-…` at
    Cloudflare. Servera makes another by itself, in about two minutes.
- **The recovery key stays**, or the copies elsewhere would no longer open. If it may have been read,
  change the access to the storage that holds them.
- **The key of a free `servera.run` name stays**: it cannot be changed. Whoever has it can point the
  name at a server of their own and get a certificate for it. If it may have been read, [move to a
  domain of your own](moving-domains.md) and retire the old addresses: the name is then given back.
- **The secret that signs [automatic
  takeovers](high-availability.md#automatic-takeover-three-servers-or-more) stays**: databases and the
  servers that vote would have to change it together. It is of use only to somebody who is inside your
  servers' private network.
- **The keys of two-step sign-in stay.** They are of use only together with the password. Whoever uses
  it turns it off and on again ([your account](account-security.md#two-step-sign-in)).
- **Copies of Servera from before a move** have the secrets of then: delete them ([after the
  move](servers.md#after-the-move)).
- **The old `.env` and a dump from before** are in `/var/lib/servera/rotate-secrets/<time>`, for root
  only. Delete the folder once you no longer need a backup of Servera from before that day. It keeps
  its last 14 daily ones, so that is after about two weeks. For older ones that you keep yourself, the
  dumps `upgrade.sh` made included, keep the old key with them.

In a VM of your own on a Mac ([your own computer](your-own-computer.md)), run it inside:
`limactl shell servera -- sudo /opt/servera/rotate-secrets.sh`. Servera for Mac has no way to do this yet.
For the development stack, `scripts/rotate-secrets.sh --dir deploy/dev --state-dir <a folder>` does it.

### After restoring a backup from before the secrets were replaced

Its values open only with the key of then. In `/opt/servera/.env`, put the old `SERVERA_SECRET_KEY`
back (that line only), start Servera with `docker compose up -d`, and run `rotate-secrets.sh` again.

## Recovery objectives (single server)

| | Postgres, MySQL, MariaDB | MongoDB, Redis |
|---|---|---|
| Data loss (RPO) | about 1 minute (their log is copied every minute; an older MariaDB needs it [turned on](backups.md#point-in-time-recovery-mysql-and-mariadb)) | up to the backup schedule: a day by default, an hour when hourly ([how often](backups.md#how-often)) |
| Time to recover (RTO) | server provisioning + install + restore time; minutes for small databases | same |

A synchronous standby on a second server ([high availability](high-availability.md)) reduces
Postgres data loss to zero: no acknowledged commit is lost when the database's server is.
