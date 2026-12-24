# 0059. Approving pull requests from forks

- **Status:** Accepted
- **Date:** 2026-12-15

## Context

A preview runs a pull request's code with a copy of the base environment's variables (ADR 0041).
Anyone can open a pull request from a fork, so previews never ran one: safe, but an open-source
project, whose contributions mostly come from forks, could not see them run before merging.

## Decision

1. **A project admin approves one commit.** A pull request from a fork is listed as From a Fork.
   **Run Preview…** names the commit and says it runs with a copy of the base environment's
   variables (sealed ones excepted, ADR 0051). The approval holds the commit the admin saw: the
   request names it, and is refused if the pull request's head has moved since.
2. **The preview builds exactly that commit, from the base repository.** The services built from
   the repository follow the change request's ref (`refs/pull/N/head`, `refs/merge-requests/N/head`
   on GitLab) with automatic deploys off, and each deployment is pinned to the approved commit.
   Nothing the fork pushes deploys by itself.
3. **A newer commit waits.** When the pull request moves on, its preview keeps running the approved
   commit and is listed as New Commit, and its comment says so; **Run New Commit…** approves the
   head again. Any deploy of the preview's pinned services, whoever presses Deploy, builds the
   approved commit; with none approved, or when it names another commit, it is refused. Only an
   earlier deployment of the preview can be deployed again as it was. The repository and the branch
   that the preview's services are built from are a project admin's to change.
4. **A server that gives no commit by its id** (some Gitea and Forgejo setups) is asked for the ref
   instead, and the build goes on only if the ref's head is the approved commit.
5. The approval, with the commit and who gave it, is in the audit log.

## Alternatives considered

- **Trusting contributors** (run every pull request of someone who had one merged). Convenient, but
  an account can change hands or be compromised, and the variables are the project's.
- **Running fork previews without variables.** Most apps do not start without theirs, so the preview
  would show little; the approval says plainly what is shared instead.

## Consequences

- The approval guards what the preview builds from the pull request. It is no boundary against the
  project's own members: they may run code of their own in the project, as anywhere in it.
- A preview from a fork is never newer than what an admin read. Reviewing the diff before approving
  stays the admin's job: Servera cannot tell good code from bad.
- Previews still copy variables from the base environment; a project whose base holds secrets no
  contributor may reach should copy from a staging environment, as before.
