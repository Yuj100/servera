# OpenList on Servera

A file list and WebDAV server over your cloud drives (S3, Google Drive, OneDrive and many more); it can mount a Servera bucket as one of them.

- Category: Productivity
- License: AGPL-3.0
- Website: https://doc.oplist.org
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/openlist/compose.yaml

## What it creates

- OpenList: on its own domain (`openlistteam/openlist:v4.2.10`)

Generated for it: OPENLIST_ADMIN_PASSWORD.

## The first sign-in

admin with OPENLIST_ADMIN_PASSWORD. OpenList's setup page makes its first visitor the admin, so the container makes the admin itself before it serves, and that page is never open. It changes nothing once there is an admin, so change the password in OpenList, not in the variables. Visitors without an account see nothing: the guest user is off, and nobody can sign themselves up. Add your drives under Manage → Storages; for a Servera bucket, choose the S3 driver, enter the bucket's endpoint, name, region and keys, and turn on Force path style. WebDAV is at https://<domain>/dav, with the same user and password; it only reads until you tick WebDAV manage for the user under Manage → Users.

## Start it

`servera add -t openlist`, or press + on a Servera dashboard and type OpenList.
