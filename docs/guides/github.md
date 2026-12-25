# GitHub

Servera connects to GitHub through a **private GitHub App that you own**. Each Servera installation
creates its own app; no shared third-party app ever gets access to your code. GitLab, Gitea and
Forgejo connect with an access token instead: [their guide](git-servers.md).

## Set up (one click)

1. Settings → Sources → **Add Source** → **GitHub**. Name an organization, or leave the field empty
   for your personal account. Tick **Use it for other accounts too** for the repositories of more
   than one organization or person.
2. GitHub shows the app Servera prepared. Confirm with **Create GitHub App for <account>**.
   GitHub may ask you to re-authenticate first (sudo mode).
3. GitHub sends the app's credentials back to Servera, which stores them encrypted, and opens the
   install page. Choose **All repositories** or select repositories, then **Install**.
4. You land back on Settings → Sources, where the account is a line of the list. Its ⋯ menu leads to
   its repositories on GitHub and to the app's settings, and disconnects GitHub.

**Add Source** → **Another GitHub Account** installs the app on more accounts or organizations.
GitHub installs a private app only on the account that owns it: for an app made private (the
default, and every app made before v0.1.0-rc.17), the dialog opens its settings on GitHub, where
**Make public** lets other accounts install it on their own repositories only; it gives them
nothing of yours.

Anyone can then install it, so an account that installs it by itself is not used by workspaces
with every account until you **Approve** it in Settings → Sources. Accounts added from Servera, the
app's own account and the accounts it was installed on before are approved. A workspace given an
account by name may use it either way.

The first workspace uses every account, and an account you connect while you are in another
workspace is given to that one. With more than one workspace, **Workspaces…** in an account's ⋯ menu
says which workspaces may use it: their members list, build and preview only those accounts' private
repositories. The token in `SERVERA_GITHUB_TOKEN` is one more line of the list. See
[Workspaces](workspaces.md#github).

## What the app can do

| Permission | Used for |
|---|---|
| Contents: read, Metadata: read | cloning repositories for builds, detecting new commits |
| Pull requests: read & write | finding the pull requests to preview, and keeping one comment on each with its preview's links ([previews](previews.md)) |
| Commit statuses: read & write | reading other CI's statuses for Wait for checks; deploy results next to commits when the app lacks Checks: write |
| Checks: read & write | each deployment as a check run, "servera/<service> (<environment>)", next to its commit ([On GitHub](#on-github)); Wait for checks: reading a commit's check runs (GitHub Actions and other apps) |
| Deployments: read & write | each deployment of a service with a domain in GitHub's deployments, with View deployment on its pull request |

Apps created before pull request previews ask for **Pull requests: read** only: previews work with
it, and their links show in the commit statuses; to get the comment as well, set Pull requests to
Read and write in the app's settings and accept it on the installation.

Apps created before Servera asked for **Checks: read** do not have it. Add it on GitHub (the app's
settings → Permissions & events → Checks: Read-only, and subscribe to the **Check suite** and
**Status** events), then accept the new permission on the installation. Until then a service that
waits for checks skips its pushes with a message saying they cannot be read.

Apps created before v0.1.0-rc.17 have **Checks: read** and no **Deployments**: Settings → Sources
says so under each account and offers **Allow on GitHub**, which opens the app's permissions there.
Set Checks and Deployments to Read and write and save; GitHub then asks each account the app is
installed on to accept (the installation's settings, or the email GitHub sends). Until then deployments show as
commit statuses, as before.

Servera requests a short-lived installation token (one hour) per account when it needs one; tokens
are passed to the build for that clone only and are never written to disk or logs.

**Choosing a repository and branch.** Settings → Source lists the repositories the app can read,
newest push first, searched as you type; a public repository it cannot list is entered as
owner/name. Branch lists the repository's branches, read from GitHub, with its default branch
marked; when GitHub cannot be read the branch is typed instead. A deployment from GitHub shows its
commit's author and their avatar: GitHub names them on a push; for a deploy by hand Servera asks
GitHub whose account the commit's address belongs to (a GitHub private commit address,
`…@users.noreply.github.com`, says it directly). A commit whose address no GitHub account has shows
GitHub's mark instead.

## Deploying on push

- **Public installations** (dashboard on a public HTTPS domain): the app is created with a webhook
  at `https://<dashboard>/api/github/webhook`. Pushes deploy immediately. Every request is verified
  with the app's webhook secret (HMAC-SHA256).
- **Local installations** (`*.localhost`, private networks): GitHub refuses webhook URLs it cannot
  reach, so the app is created without one. Servera polls the tracked branches every 30 seconds
  instead, which works the same, just slightly later.
- Polling also runs on public installations as a safety net for missed webhook deliveries.
- Services with **watch paths** only deploy when a changed file matches one of them. A service with
  a root directory and no watch paths deploys only when a file under its root directory changed
  ([ADR 0078](../adr/0078-root-directory-watch-scope.md)). In the service's settings, the root directory
  and watch path fields offer the repository's folders, and for watch paths the file types under each
  (`/apps/api/**`, `/apps/api/**/*.ts`), as the branch's head lists them. Webhooks carry
  the changed files; polling asks GitHub's compare API for the files changed since the deployed
  commit. When the changes cannot be listed (a repository outside GitHub, an API error, or more than
  300 changed files), the commit deploys.
- **A branch per environment**: the branch is a setting of the service in each environment (Settings
  → Source → Branch; the environment is chosen in the menu of its name in the bar). An app can track `main` in
  production and `development` in a development environment; a push deploys only the environments
  whose branch it is on. An empty branch means the repository's default branch.

Deployments are only reported by installations reachable from the internet, so links on GitHub
always open.

## On GitHub

Each deployment of a service from GitHub shows on its commit, in the pull request's checks and on
the commit list, as **servera/<service> (<environment>)**: Building, then Live, Failed or
Cancelled, with a summary and **Details**, which opens the deployment in Servera. The check has the
name the commit status had, so a branch rule that requires it keeps working.

A service with a domain is also a GitHub deployment, in an environment named
**<environment> – <service>** (`production – web`): the repository's **Deployments** list shows the
latest of each with its address, and a pull request shows **View deployment**, which opens the site
(the preview's, for a preview). A newer deployment marks the one before it inactive, and a closed
pull request's preview goes inactive with it. Services without a domain (workers, cron jobs,
databases) have no address to show and only get the check.

**Build logs on GitHub.** A failed build's check says what failed in one line. Project → Settings
→ Environments → **Build logs on GitHub** adds the last 50 lines of the log to the check. It is off
unless you turn it on, and works only for private repositories: everyone who can read the
repository reads its checks, including members of the organization who cannot see the project in
Servera. Values Servera knows to be secret are replaced by `••••`: sealed variables, variables whose
names say they are secrets (`…PASSWORD`, `…SECRET`, `…TOKEN`, `…KEY` and the like) and connection
strings with a password. Whatever else the build prints is shown as it is. See
[ADR 0064](../adr/0064-github-deployments.md).

## Wait for checks

Settings → Source → **Wait for checks**, under **Deploy on push**, makes a push wait for the commit's
GitHub checks before it deploys (GitLab, Gitea and Forgejo:
[their guide](git-servers.md#wait-for-checks)):

- The deployment appears at once as **Waiting for Checks**, with the check it waits for.
- When every check run and commit status has passed (success, neutral or skipped), it is queued and
  deploys as usual. Servera's own `servera/…` checks and statuses are left out.
- When one fails (failure, error, cancelled, timed out, action required), nothing is deployed: the
  deployment says **Its checks failed** and which one. The running deployment keeps running.
  **Deploy Anyway** on its page deploys the commit without them.
- A commit with no checks at all deploys after two minutes: CI usually registers its checks seconds
  after the push. Checks that have not finished after six hours skip the deployment.
- A newer push replaces a deployment still waiting: the older one is skipped.
- Deleting the service, its environment or its project removes a deployment still waiting.
- Servera looks every 20 seconds; with a webhook, a finished check suite or status wakes it at once.
- Only pushes wait. Deploying by hand, redeploying and putting one back never do.


## Moving from a local to a public installation

An app created by a local installation has no webhook and points to a local URL. After installing
Servera on a server, disconnect nothing locally; simply add GitHub in the server's Settings →
Sources, which makes a new app. Delete old apps on GitHub under Settings → Developer settings → GitHub Apps when no longer
needed.

## Fallback without the app

`SERVERA_GITHUB_TOKEN` (a fine-grained personal access token with read access) still works for
cloning private repositories. The app takes precedence when it is installed on the repository's
owner.

## How credentials are used

- A token is sent only to `https://github.com/<owner>/` of the repository being built. Submodules
  from the same owner can use it; submodules elsewhere are cloned without credentials, and only over
  HTTPS.
- Repositories on other hosts never receive a GitHub token; public ones build as usual.
- Repository URLs with embedded credentials (`https://user:token@...`) are rejected: they would be
  stored in the service configuration. Use the app or `SERVERA_GITHUB_TOKEN` instead.
