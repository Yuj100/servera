# Odoo on Servera

Open-source business apps (CRM, sales, invoicing, inventory, projects, website) in one suite, on Postgres.

- Category: Business
- License: LGPL-3.0
- Website: https://www.odoo.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/odoo/compose.yaml

## What it creates

- Odoo: on its own domain (`odoo:20`)
- Postgres: managed database (`postgres:18`)

Generated for it: ODOO_ADMIN_PASSWORD, ODOO_MASTER_PASSWORD, POSTGRES_PASSWORD.

## The first sign-in

admin@example.com (ODOO_ADMIN_EMAIL) with ODOO_ADMIN_PASSWORD. A new Odoo database's admin is admin / admin, and its database manager lets anyone create one, so the template turns the manager off (with a generated ODOO_MASTER_PASSWORD behind it) and sets the admin's sign-in before Odoo first serves; the first start takes a minute while it installs. These variables are read on the first deploy only, so change the password in Odoo afterwards, from your profile. Install apps (CRM, Sales, Invoicing…) from the Apps menu, and set up outgoing email in Settings so invitations and password resets are sent.

## Start it

`servera add -t odoo`, or press + on a Servera dashboard and type Odoo.
