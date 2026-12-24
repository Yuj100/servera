# Buckets

A bucket is private, S3-compatible object storage for uploads, user files, exports and static
assets. It works with every S3 client and SDK (AWS SDKs, `aws s3`, rclone, boto3, Laravel's
`s3` disk, Active Storage…). Servera runs it on [Garage](https://garagehq.deuxfleurs.fr) next to
the control plane ([ADR 0017](../adr/0017-object-storage.md)).

## Create one

- Dashboard: **+ → Bucket** in the project.
- CLI: `servera bucket create Uploads`
- MCP: `create-bucket`

A bucket is a service on the project's map. **Each environment gets its own bucket and access key**, so
staging never touches production's files; a new environment gets its buckets when it is created.

## Use it from a service

Reference the bucket's variables from the service that uses it (Railway's names). **Connect** on the
bucket's page has each of them to copy, and under **References** what stands for it in a variable.
**Copy All** copies them as lines to paste into a service's variables, or into a `.env` file elsewhere:

```bash
S3_BUCKET=${{Uploads.BUCKET}}
S3_ACCESS_KEY_ID=${{Uploads.ACCESS_KEY_ID}}
S3_SECRET_ACCESS_KEY=${{Uploads.SECRET_ACCESS_KEY}}
S3_ENDPOINT=${{Uploads.ENDPOINT}}
S3_REGION=${{Uploads.REGION}}
```

| Variable | Value |
|---|---|
| `BUCKET` | the S3 bucket name, e.g. `uploads-k3x9q2ab` |
| `ACCESS_KEY_ID`, `SECRET_ACCESS_KEY` | a key that can use this bucket only |
| `ENDPOINT` | `https://s3.<apps domain>` (covered by the apps wildcard DNS record) |
| `PRIVATE_ENDPOINT` | `http://s3.storage.servera.internal`, the same buckets inside the private network |
| `REGION` | `servera` |

Use **path-style** URLs (`endpoint/bucket/key`); most SDKs need one option for that:

| Client | Setting |
|---|---|
| AWS SDK for JavaScript v3 | `forcePathStyle: true` |
| boto3 | `Config(s3={"addressing_style": "path"})` |
| AWS CLI | `aws configure set default.s3.addressing_style path` |
| Laravel | `'use_path_style_endpoint' => true` |
| Rails Active Storage | `force_path_style: true` |
| rclone | `force_path_style = true` (provider `Other`) |

### Inside the private network

With `${{Uploads.PRIVATE_ENDPOINT}}` in place of `ENDPOINT`, a service reaches the bucket without leaving the
private network: no public address, no DNS record and no certificate is needed, and the address stays the same
when you change the installation's domain or publish it
([ADR 0127](../adr/0127-a-private-address-for-buckets.md)). It works from every server, over the encrypted
mesh. Bucket, keys and region are the same.

- **Presigned URLs need `ENDPOINT`.** A link signed with the private address opens for nobody outside. If
  your app has one setting for both, use `ENDPOINT`; if it has a separate one for public links, give that one
  `ENDPOINT` and the other `PRIVATE_ENDPOINT`.
- **It is `http`,** so turn SSL off where an app has a switch for it.
- **It leads nowhere during a build,** or from outside the installation, such as your own computer.
- **"This server's agent is older than the buckets' private address"** in a deployment: update that server
  under Settings → Updates → Update Servers, then deploy again.

### What works

Presigned URLs, multipart uploads and the usual object operations work. There are no public
buckets: share files with presigned URLs, or serve them through your app.

## From a Compose file

An app's Compose file that ships MinIO (or its fork Silo, or RustFS) gets a bucket in its place,
whether you import the file or create one of the templates that need one
([ADR 0080](../adr/0080-s3-servers-in-compose-files-become-buckets.md)):

- The services that use it get the bucket's `ENDPOINT`, `ACCESS_KEY_ID`, `SECRET_ACCESS_KEY`,
  `BUCKET` and `REGION` in place of the file's URL, root user, root password, bucket name and
  region. A `minio/mc` service that only created the bucket is left out.
- **Browser access (CORS)** is on for such a bucket: web pages on any site may use it with presigned
  URLs and signed requests, as apps that upload from the browser need. Every request still needs a
  signature. Turn it off in the bucket's **Settings**, or on for a bucket you created yourself. A CORS
  rule you set with an S3 client stays yours: Settings then says **Your own rule**.
- The app gets the bucket's own key, not MinIO's root credentials: it cannot create other buckets.
  An app that does at run time fails with *Access Denied*; keep its MinIO a container by turning
  **Servera Bucket** off on its card in the import.
- A variable that names MinIO's host without a URL (`MINIO_ENDPOINT=minio:9000`) is listed in the
  preview: set it to the host of `ENDPOINT`, and the app's SSL setting to match its scheme.
- Path-style addressing stays the app's own setting, which these files usually set already
  (`AWS_S3_FORCE_PATH_STYLE`, `S3_FORCE_PATH_STYLE`…).

## Credentials

**Connect** on the bucket's **Overview** has what a client asks for, each to copy: endpoint, name, region
and keys. `servera bucket credentials` prints them as a `.env` block. **Settings → Keys → Reset…**
(`--reset`) issues a new key, revokes the old one immediately and redeploys the services that reference
the bucket.

## Backup and restore

With [copies elsewhere](backups.md#copies-elsewhere) set up (Settings → Backups), every bucket is
copied there **every hour**: new and changed objects only, each encrypted with the installation's
recovery key, plus an encrypted manifest of the bucket's objects. Objects deleted from the bucket stay
in the copy for 30 days. **Backup** on the bucket's Overview says when it was last made; **⋯ → Back Up
Now** makes it immediately. A backup that fails says since when and why, there and among
[what needs you](needs.md).

**⋯ → Restore…** writes every object of the backup back into the bucket (replacing objects with the same
name, keeping the others).

- **The bucket is empty, its backup is not.** Servera does not copy the emptiness: it may be an accident.
  **Restore…** brings the objects back. If you emptied it on purpose, **⋯ → Empty Backup…** lets the
  backup follow.
- **A restore broke off.** The hourly backup waits, so that nothing leaves it. **Restore…** again, or
  **⋯ → Back Up as It Is…** when you do not need the rest.
- **The storage has lost the bucket** (a new disk, a new server): its page says **Down**. **Restore**
  creates it again with the same name and a new key, brings its objects back and redeploys the services
  that use it. Without a backup, **Create Again** does the same with an empty one.

- **The storage does not answer**: its buckets say **Cannot reach**, on the map and in the list. They are in
  the container `servera-storage` on the server Servera itself runs on; `docker logs servera-storage` there
  says why. What is in them is not lost by that.

After losing a server, restore the control plane first ([disaster recovery](disaster-recovery.md)): its
buckets then restore from their backups.

Between two backups, new objects exist on one disk only. Data that must never be lost between
them belongs in a database too, or in an application-level second write.

## Deleting

Deleting a bucket service (or its environment or project) revokes its keys at once. Its data is kept
for a week, and the bucket [can be put back](deleted.md) with it; its services then get new keys. Its
backup is kept as described above.

## Limits

- Buckets live on the control-plane server's disk (`/var/lib/servera/storage`), not yet replicated
  to others; the hourly backup is the protection against losing that disk.
- No bucket versioning, lifecycle rules or public website hosting yet.
