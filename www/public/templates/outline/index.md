# Outline on Servera

Team wiki and knowledge base with real-time collaborative editing, signing in through your OpenID Connect provider or emailed links, on Postgres and Redis; files live in a bucket on the control plane's disk.

- Category: Productivity
- License: BSL-1.1
- Website: https://www.getoutline.com
- Template: https://github.com/servera-build/servera/tree/main/templates/outline
- Deployed and checked on a test server every night.

## What it creates

- Outline: on its own domain (`outlinewiki/outline:1.13`)
- Files: bucket (`pgsty/silo:RELEASE.2026-12-16T00-00-00Z`)
- Postgres: managed database (`postgres:18`)
- Redis: managed database (`valkey/valkey:9`)

Generated for it: MINIO_ROOT_PASSWORD, POSTGRES_PASSWORD, SECRET_KEY, UTILS_SECRET.

## The first sign-in

No passwords: people sign in through an OpenID Connect provider or with an emailed link, and both are off at first, so nobody can sign in. Outline's page offers to create the workspace and its admin to whoever opens it first, so the container creates the workspace itself before it serves (the first start migrates for a minute or two), with OUTLINE_ADMIN_EMAIL as its admin. Right after deploying: 1. In your provider (the Pocket ID or Keycloak template, or Google), make an OpenID Connect client with the callback URL https://&lt;domain&gt;/auth/oidc.callback, and make sure your account's email is marked verified there (in Pocket ID, tick it on the user). 2. On the Outline service, set OIDC_CLIENT_ID, OIDC_CLIENT_SECRET and OIDC_ISSUER_URL (Pocket ID: https://&lt;its domain&gt;; Keycloak: https://&lt;its domain&gt;/realms/&lt;realm&gt;; Google: https://accounts.google.com), and OUTLINE_ADMIN_EMAIL to that email, then redeploy. 3. Sign in with the provider: that email is the admin. Until the admin first signs in, each start sets its email from OUTLINE_ADMIN_EMAIL; afterwards change it in Outline. Everyone else who can sign in at the provider joins as a member, so with Google limit it under Settings → Security (allowed domains, or invites only). For emailed links instead, or as well, set the SMTP_* variables; a link signs in only people Outline knows (the admin, people invited). Uploads go from the browser straight to the bucket, so the installation's S3 endpoint must be reachable from people's browsers. Creating it needs object storage on the installation.

## Start it

On a Servera installation: New Project → Template → Outline, or `servera add -t outline`.
