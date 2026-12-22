# DocuSeal on Servera

Create, fill and sign documents online, with a PDF form builder, signing links by email and an API, on Postgres.

- Category: Productivity
- License: AGPL-3.0
- Website: https://www.docuseal.com
- Compose file, deployed and checked every night: https://github.com/servera-build/servera/blob/main/templates/docuseal/compose.yaml

## What it creates

- DocuSeal: on its own domain (`docuseal/docuseal:3.4.3`)
- Postgres: managed database (`postgres:18`)

Generated for it: DOCUSEAL_ADMIN_PASSWORD, POSTGRES_PASSWORD, SECRET_KEY_BASE.

## The first sign-in

admin@example.com (DOCUSEAL_ADMIN_EMAIL) with DOCUSEAL_ADMIN_PASSWORD. DocuSeal asks whoever opens it first to create the admin on a setup page and no variable fills it, so the template makes the account, the admin, the app URL and the signing certificate itself before DocuSeal answers on its domain, and the setup page is never open. These variables are read on the first deploy only, so change the email and password in DocuSeal afterwards, and the company name (DOCUSEAL_COMPANY_NAME) and the App URL its signing links use under Settings → Account, for example after moving it to a domain of your own. To send signing requests by email, set up SMTP under Settings → Email.

## Start it

`servera add -t docuseal`, or press + on a Servera dashboard and type DocuSeal.
