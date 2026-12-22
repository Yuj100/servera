# Importing a Docker Compose file

Most self-hosted apps publish a `docker-compose.yml`, and many apps people move to Servera have one
of their own. Import it and each Compose service becomes a Servera service: its own deployments,
logs, domain, scaling and backups. Official database images become managed databases. Nothing runs
`docker compose`, and the services are ordinary services afterwards
([ADR 0038](../adr/0038-docker-compose-import.md)).

## Start an import

- **Dashboard:** **+ → Compose File**, or paste the whole file into the field of **+**, or drop it on
  the window. From the Projects page it makes a new project; in a project it is added to that one. A
  file that comes over whole is imported at once, or after **Look It Over First**; one that leaves a
  value to fill in, or something Servera does not carry over, opens the preview.
- **CLI:** `servera compose import docker-compose.yml` (below).
- **MCP:** the `import-compose` tool, with `dryRun` to see the plan first.

The file can be pasted, chosen from your computer or fetched from an `https://` URL. A GitHub page
link (`https://github.com/owner/repo/blob/main/compose.yaml`) is read as its raw file. Files are at
most 256 KiB.

## The preview

Nothing is created until you import. While you edit the file, the right side draws what it becomes,
as the canvas will look after the import: the same cards in the same places, and a line from each
service to the services it reaches.

- **Each card** shows what the service becomes (an image, a managed database and its version, or a
  build waiting for its repository) and how it is reached: a **domain**, a **TCP proxy**, or
  **private**. A number in amber counts the settings that are not carried over.
- **Click a card** for its details:
  - whether a database is a managed one or a plain container;
  - how it is reached from outside;
  - its port, start command, health check, replicas and limits;
  - its volumes;
  - its variables, with the ones that were changed and why;
  - every setting that is not carried over, with what to do instead.
- **Variables** the file leaves to a `.env` (`${DB_PASSWORD}`) are listed on the left. **Generate**
  fills a secret with a random value. Import waits until each variable without a default has one.

## What becomes what

| Compose | Servera |
|---|---|
| `image` | an image service |
| `build` | a service without a source: connect it to its repository afterwards (the root directory is the build context) |
| an official `postgres`, `mysql`, `mariadb`, `redis`/`valkey` or `mongo` image (also `postgis/postgis`, `pgvector/pgvector`, `timescale/timescaledb`) | a managed database of the same major, or the nearest newer one Servera offers |
| an S3 server (`minio/minio`, `quay.io/minio/minio`, `bitnami/minio`, `pgsty/silo`, `rustfs/rustfs`) the other services use as one bucket | a [bucket](buckets.md#from-a-compose-file); a `minio/mc` service that creates the bucket is left out |
| `environment` | variables |
| `ports` | the first published HTTP port gets a generated domain; a database or other TCP port is offered a TCP proxy |
| `expose`, or the image's own exposed port | the service's port |
| named and anonymous `volumes` | volumes at the same paths |
| a bind-mounted directory | a volume at the same path, starting empty |
| `command`, `entrypoint` | the start command (`command` runs with the image's own entrypoint, read from its registry) |
| a `healthcheck` that calls `http://localhost…/path` | the health check path |
| `deploy.replicas`, `deploy.resources.limits`, `cpus`, `mem_limit` | replicas, CPU and memory limits |
| `restart`, `stop_grace_period` | restart policy, drain time |
| services behind a `profile` | left out, as `docker compose up` leaves them out |
| `${SERVERA_PUBLIC_DOMAIN}`, `${SERVERA_PRIVATE_DOMAIN}` | the service's own domain and private name (`${{SERVERA_PUBLIC_DOMAIN}}`), never asked for |
| a service's `x-servera: { name: … }` | the name its card shows |
| a Postgres `command` of `-c name=value` options | the managed database's start options |

**Managed databases.** A Compose database becomes a template database, with daily backups,
point-in-time recovery, the database browser, upgrades and high availability. Its credentials come
from the file (`POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB`, `MYSQL_*` and `MARIADB_*`,
`MONGO_INITDB_ROOT_*`), so the apps that use them keep working. A Postgres database is named after
its user unless the file names one, as the official image does. A database that let clients in
without a password (`POSTGRES_HOST_AUTH_METHOD=trust`, a Redis without `requirepass`, a MongoDB
without a root user) gets one. The other services' connection URLs are given it
(`redis://default:${{cache.REDIS_PASSWORD}}@cache:6379`). Turn **Managed database** off to keep the
file's image as a plain container instead.

**Connections keep working.** A service keeps its Compose name as its name on the private network,
so `db:5432` still resolves. Where Servera has to choose another name (`my_app` is `my-app`, or `db`
is taken in the project and becomes `db-2`), the other services' variables are changed to it. A
password another service copied becomes a reference to the database's own variable
(`${{db.POSTGRES_PASSWORD}}`), so changing it later changes it everywhere.

**Not carried over**, and listed on the service: mounted files (put them in the image, or their
contents in a variable), the Docker socket, `network_mode`, `privileged`, `cap_add`, devices and
GPUs, `secrets` and `configs`, `env_file`, healthcheck commands, routing labels and a database's
own `command`. Every service joins the project's one private network. `user`, `working_dir` and
`shm_size` are carried, as the service's **User**, **Working directory** and **Shared memory**
settings; a `user` that is not a name or ID with an optional `:group`, or a relative `working_dir`,
is listed instead.

Every image is looked up in its registry while the preview is drawn. One the registry does not
have, or has only behind a login, is flagged on its service before anything is created: its
deployment would fail. A file that is not valid YAML says so under the editor, and the line the
parser stopped at is marked (**Go to Line** jumps there).

**S3 servers.** MinIO and the like become a Servera bucket when the services that use them name one
bucket (`AWS_S3_BUCKET_NAME`, `S3_BUCKET`…): those services get the bucket's endpoint, key, name
and region in place of the file's, each rewrite shown in the preview. With two bucket names, or
none (an app that creates its own buckets), it stays a container and the preview says why. Turn
**Servera bucket** off to keep the file's image ([ADR 0080](../adr/0080-s3-servers-in-compose-files-become-buckets.md)).

An imported database starts empty. To bring data along, restore a dump from its Backups tab, or
import the project from Railway with its data ([guide](import-from-railway.md)).

## From the CLI

```bash
servera compose import docker-compose.yml --dry-run          # the plan only
servera compose import docker-compose.yml --generate         # random values for secret variables
servera compose import https://github.com/owner/repo/blob/main/compose.yaml \
  --set APP_SECRET=… --plain redis --public db=tcp -p shop
cat compose.yaml | servera compose import -                  # from stdin
```

`--plain` keeps a database a plain container, `--public SERVICE=domain|tcp|private` sets how a
service is reached, and `--json` prints the plan or the created services.
