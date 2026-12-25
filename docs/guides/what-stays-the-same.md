# What stays the same

From 1.0 on, what you build on Servera keeps working when Servera is upgraded within 1.x. This page says
what that covers ([ADR 0131](../adr/0131-what-stays-the-same.md)). The release candidates before 1.0 do not
promise it yet.

## What is covered

- **The API** under `/api/v1`: its routes, what they take, what they answer, their defaults, and the `code`
  of an error ([API tokens](api-tokens.md)).
- **What webhooks send** to your address ([alerts](alerts.md#webhooks)).
- **The CLI**: commands and flags, the keys of `--json`, the `SERVERA_*` variables, and that 0 means success
  ([CLI](cli.md)).
- **The files you keep**: `servera.json` and `servera.ts` ([config as code](config-as-code.md)), and
  `x-servera` in a Compose file ([Compose](compose.md)).

When something has to go, a release says so first, and it goes in a later one.

## What can still be added

These come with any release, and a program should pass over what it does not know:

- new routes, commands and flags, and new settings that may be left out
- new fields in an answer, in `--json` and in what a webhook sends
- **new values** where there is a list of them: a deployment's status, a kind of event, an error's `code`
- a higher limit

A file is different: the CLI refuses a key it does not know, and names it, since passing over it would
apply half of the file. A newer CLI reads every file of an older 1.x; for a newer file, `servera upgrade`.

## What is not covered

- **Words**: the text of errors, tables, logs and notifications, and what the dashboard looks like.
- **Extensions**, their API (`/api/ext/v1`) and their pages (`/api/v1/extensions`), while they are a beta.
- **Routes that only Servera's own pages and servers use**: the ones that begin with `/auth/passkey`,
  `/auth/confirm`, `/me/passkey`, `/me/confirm`, `/cli/login`, `/domain-move`, `/github/manifest`,
  `/github/setup`, `/setup` and `/system/home`, `/projects/{id}/arrange`, and what is not in the
  [API reference](api-tokens.md#api-reference).
- **How Servera keeps things**: its database, the folders on a server, the names of its containers, and the
  stored form of a [saved template](project-templates.md).
- **What a security fix has to change.** Its release notes say so.
