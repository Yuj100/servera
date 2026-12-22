# API tokens

API tokens let CI jobs, scripts, the CLI and AI agents (`servera mcp`) use the API as you. Create
them in the dashboard (Settings → API tokens), from a project (project → Settings → **Tokens**,
which makes a token for that project only with Read only = `viewer`, Deploy = `member` or
Full = `admin` access), or with the CLI:

```bash
servera token create "GitHub Actions" --project shop --role member --expires-in 90
servera token list
servera token revoke 01a2b3c4 -y
```

Use a token with `SERVERA_URL` and `SERVERA_TOKEN`, or `servera login <url> --token <token>`.
The value is shown once; Servera stores only its SHA-256 hash.

In the dashboard, **Create Token** asks for a name, an expiry (90 days unless you choose otherwise),
the access and the projects. The list shows each token's reach and access, when it was last used,
and marks one that expires within a week or has expired; expired ones sit at the bottom. Each
`servera login` makes a token of its own: they are listed apart, one line per machine, where
**Revoke All** signs the CLI out on that machine.

## API reference

`GET /api/v1/openapi.json` returns the OpenAPI 3.1 document built into the running version of
Servera. You can download it without signing in. It covers every HTTP route under `/api/v1`, from
sign-in to the installation's settings. The change stream, the two live log streams and the terminal
WebSocket are outside the document.

Each operation's `x-servera-access` gives the minimum project or workspace role, or one of
`public`, `signed-in` and `instance-admin`. `x-servera-asks` marks those that may wait for a person's yes
([Ask first](ask-first.md)). Check the description for additional requirements, such
as a workspace member role to create a project, the admin role in both workspaces to move one, or
instance administrator access to enable writes in a database query.

A service that is a database has a `database` object: its `engine` (MariaDB is `mysql`, Valkey is
`redis`), and whether it can do `importFromUrl` and `pointInTimeRecovery`. Read these rather than
the service's `template`: they can depend on more than the engine, and a standby has neither.

## Scopes

| Option | Effect |
|---|---|
| `--project` (repeatable) | the token sees and changes only these projects; others look like they do not exist |
| `--role viewer` | read-only: status, logs, metrics (not variables, which hold secrets) |
| `--role member` | deploy: change settings and variables, deploy, restart, scale, run commands in containers (and so read and change the data of the project's databases) |
| `--role admin` | also delete services and environments, manage webhooks, restore backups, rotate passwords |
| `--expires-in N` | the token stops working after N days |

A new token also **asks first**: what would lose data or open it to strangers waits for a person's yes
([Ask first](ask-first.md)). A token that only deploys apps never meets a question. For a script that, say,
restores a backup every night, a person can turn it off for its token in the dashboard, or when creating it
(`POST /tokens` with `"asks": false`, from a signed-in session). Tokens made before this existed do not ask.

The role is a ceiling: a token never has more rights than its user. A token with any restriction
also cannot create projects or move them between workspaces, manage workspaces or see their
members, import from Railway, create or list other tokens, approve CLI logins, or see or change
installation settings (nodes and their metrics, backups, GitHub and its repository list). It can
revoke itself.

A token limited to projects can still deploy any GitHub repository the installation can read (its
GitHub App or `SERVERA_GITHUB_TOKEN`), which an agent needs to add services. Give the installation
access only to the repositories you deploy.

A member can open a shell in a database's container, so the database browser's read-only mode and
its admin-only writes guard against mistakes, not against a member. With a token that asks, that shell
waits for a yes. A member's token can read a database's password all the same: give an agent `viewer` when it
must not touch data.

No API token, restricted or not, can read the backup recovery key or change where backups go:
those need a signed-in session in the dashboard.

Recommendations:

- **CI deploying one project:** `--project <it> --role member --expires-in 365`.
- **AI agents:** `--project <the ones it works on> --role member`; give `admin` only when the agent
  must delete things. Leave asking on.
- **Monitoring scripts:** `--role viewer`.

Tokens created by `servera login` ask first and are named "CLI on <hostname>". Approved for *Me, everywhere*
they have all your rights and no end; approved for *My agent, on this project* they see that project only and
end after 30 days, and carry the agent's name. `servera logout` revokes them (use `--keep-token` to only
forget it locally). Every token creation and
revocation is in the audit log, and the list shows when each token was last used.

## Errors

An error answers with an HTTP status and a JSON body:

```json
{"error": "final backup failed, nothing was deleted: the database is not running", "code": "final_backup_failed"}
```

`error` is written for people and may be reworded in any release. `code` is there only on the errors
a client tells apart by more than the status, and it does not change; branch on `code`, never on
`error`. The codes:

| Code | Status | When |
|---|---|---|
| `needs_approval` | 409 | A person has to allow it first. `approval` says what is asked: `{"id", "what", "facts", "expiresAt", "url"}`. Nothing was done; the same call passes once after the yes. |
| `approval_refused` | 403 | A person refused it a moment ago. |
| `final_backup_failed` | 409 | Deleting a project or a database service stopped because a database's final backup failed. Nothing was deleted. Either can be deleted anyway by sending the delete again with `"skipFinalBackup": true`. |
