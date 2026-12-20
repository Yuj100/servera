# Apache Superset on Servera

Business intelligence: dashboards, charts and SQL exploration over your databases, on Postgres and Valkey. Needs about 1 GB of memory.

- Category: Analytics
- License: Apache-2.0
- Website: https://superset.apache.org
- Template: https://github.com/servera-build/servera/tree/main/templates/superset
- Deployed and checked on a test server every night.

## What it creates

- Superset: on its own domain (`apache/superset:6.1.0`)
- Postgres: managed database (`postgres:18`)
- Valkey: managed database (`valkey/valkey:9`)

Generated for it: POSTGRES_PASSWORD, SUPERSET_ADMIN_PASSWORD, SUPERSET_SECRET_KEY.

## The first sign-in

admin (SUPERSET_ADMIN_USERNAME) with SUPERSET_ADMIN_PASSWORD. The container creates the admin before Superset serves, while it has no user yet (the first start migrates for a minute or two), so change the password in Superset afterwards, not in the variables. Sign-up is off: add people in Settings → List Users. The image has no database drivers: it installs the Postgres one, and for other databases add a variable SUPERSET_EXTRA_PACKAGES with their pip packages (pymysql clickhouse-connect) and redeploy. Alerts and reports, thumbnails and asynchronous SQL Lab queries need a Celery worker, which the template leaves out.

## Start it

On a Servera installation: New Project → Template → Apache Superset, or `servera add -t superset`.
