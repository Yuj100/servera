# 0091. The CLI in step, and a server from the start

- **Status:** Accepted
- **Date:** 2026-12-21
- **Refines:** [0088 A Mac as a server, in one click](0088-a-mac-as-a-server-in-one-click.md)

## Context

Two things stood between a person and "set this up on my Mac" said to an agent.

**What runs where.** A service was placed by Servera, on a server that takes work; a Mac or another
machine behind a router (ADR 0085) takes work only when something is moved to it. An agent could
create a service without deploying it and move it before its first deploy, but a database template
deploys at once, so it ran on the paid server first and then had to be moved; and nothing told the
agent any of this.

**Which CLI.** The MCP server is the `servera` CLI. A person found theirs at v0.1.0-rc.24 against an
installation at rc.34, with no way to see that, and no way to update it but finding the installer
again.

## Decision

### 1. A server from the start

Creating a service (`POST /projects/{id}/services`) and a template's services
(`POST /projects/{id}/stacks/{key}`) take a `nodeId`: the server they run on from their first
deployment, in every environment, as after a move (the placement keeps an instance where it is). A
server the administrator took out of placement is refused to anyone else (ADR 0042). On a server
behind a router a template's TCP proxies are left out: nothing reaches that server from outside.

The CLI takes `--server <name or id>` (`servera add`, `servera deploy`, `servera up --new`); the MCP
tools `create-service` and `deploy-template` take `server`, and `deploy-directory` takes it for a
service never deployed. The MCP server's instructions say to use it when the person names a machine.

### 2. The CLI says when it is behind, and updates itself

- `servera version` prints the CLI's version and the signed-in installation's
  (`GET /system/version`), and says to upgrade when the CLI is older.
- `servera upgrade` installs the CLI of the installation's version (the newest final release when
  not signed in, or `--version`): the release's archive for this system, checked against its
  `checksums.txt`, written beside the running program and renamed over it (on Windows the old one is
  moved aside first). MCP clients are restarted afterwards to load it. It only ever goes up on its
  own: against an older installation it says so and changes nothing, since an older CLI may lack
  the upgrade command itself (rc.35 put rc.34 in its place before this rule); `--version` goes back
  when asked.
- The newest release is chosen as the server chooses its own: the highest version among the last 30
  releases, without pre-releases unless the CLI is one itself. A CLI built from a commit takes the
  newest pre-release while there is no final release. `/cli/install.sh`, handed out by a server built
  from a commit, follows the same rule.
- Other commands print one line on stderr when the CLI is older, asking the installation at most
  once a day (cached next to the config); never for `servera mcp`, whose output is the protocol, nor
  when stderr is not a terminal, nor with `SERVERA_NO_UPDATE_NOTICE`.
- The MCP `whoami` tool says whether the CLI is older, so an agent can tell the person.
- Every call names the CLI's version and system in its `User-Agent`
  (`servera-cli/v0.1.0-rc.54 (darwin/arm64)`). Nothing reads it yet. A later server can answer an old
  CLI in the old way, or tell it to upgrade; a CLI that did not say it could never be told apart.

A CLI built from a commit (`main-…`, `dev`) is never called old.

## Consequences

- An agent asked for "my Mac" creates everything there, and the paid server never runs it.
- A CLI from before this release has no `upgrade`: it is installed once more by hand, then keeps
  itself in step.
