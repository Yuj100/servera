# Upgrading Servera

Servera releases are versioned container images (`ghcr.io/servera-build/servera-server` and
`servera-agent`, `linux/amd64` and `linux/arm64`, signed with cosign) built by the release workflow
for every `v*` tag ([ADR 0015](../adr/0015-releases-and-upgrades.md)). Any earlier release upgrades
directly to the newest one ([ADR 0021](../adr/0021-upgrade-compatibility.md)).

## Is there a new version?

**Settings → Updates** opens with where the installation stands: up to date (and when it was
last checked, with **Check Now**), a newer release available (with **Upgrade**), an upgrade running,
or the last one failed (with **Try Again**). Below are the notes of every release an upgrade brings
(newest first), or, when up to date, the notes of the version you run; then every server with its
agent's version, how the last upgrade went (with its log), and the command that does the same from a
terminal. The Settings tab shows a dot when a newer release exists.

Administrators also see it at the top of **Projects**, with the release's headlines and **Update**.
**Not now** puts it aside until the next release. It cannot be put aside when the installation is two
releases behind or more, or when a release fixes a security issue. After an upgrade, Projects says
so once, with **What's New**
([ADR 0069](../adr/0069-update-notice-and-release-notes.md)). An installation on a final release is offered final releases; one on a release
candidate is offered the next candidate too. The control plane asks GitHub every hour, and keeps what it found across restarts (a plain request that reveals only that an installation of your version
exists). Turn it off with `SERVERA_UPDATE_CHECK=off` in `/opt/servera/.env`.

On the server:

```bash
sudo /opt/servera/upgrade.sh --check
```

## Upgrade from the dashboard

**Settings → Updates → Upgrade** ([ADR 0022](../adr/0022-one-click-upgrades.md)): confirm with your
password (and a current code, with two-step sign-in on), and Servera upgrades itself the way the command below does, backup and automatic
rollback included.

- The button starts the **upgrader** on the control plane's server: a one-off container of the new
  release's agent image (`servera-upgrader`) that runs that release's `upgrade.sh`. It is neither
  the control plane nor the agent, so it keeps going while both restart.
- While they do (a few seconds), a page your browser has not loaded yet says **Cannot Reach Servera**,
  and opens by itself when it is back.
- The images are the release's own, by digest: its `images.txt`, published with the release by the
  workflow that verified their signatures. The API takes only the newest release's version, never
  an image name, and only from an owner's dashboard session or paired app, with the password.
- The page shows one list of steps: downloading, backing up, restarting Servera, then the other
  servers. While Servera restarts (a few seconds) the page waits for it without errors, and your
  session stays: it is kept in Servera's database. Once the new version answers, the page loads
  that version's dashboard, which shows how it ended: **Servera is on vX** with the versions, the
  servers and how long it took, or **Went back to vY** with the reason and the log. You can close
  the page meanwhile; Projects says how it ended, and the result is kept in
  `/var/lib/servera/upgrade/status.json`, the log beside it.
- **One upgrade carries every server** ([ADR 0070](../adr/0070-one-click-upgrade-of-every-server.md)):
  once Servera runs the new version, it upgrades each other server's agent the same way, one at a
  time, stopping at the first that does not come back. The page shows them; it does not have to
  stay open. **Upgrade Servers** in the Servers section does the same for servers left behind.
  A server that cannot reach the registry for a moment (a laptop just woken or on another network)
  keeps trying for about a minute and a half before it gives up; asleep or offline, it is left
  behind with the reason, and Upgrade Servers takes it on once it is back.
- A deploy running at the time is restarted: the page says so first.

The button needs a release that publishes `images.txt` (from v0.1.0-rc.5 on) and an agent that can
start the upgrader: an installation older than that upgrades with the command once.

## Upgrade the control-plane server from the terminal

```bash
sudo /opt/servera/upgrade.sh
```

upgrades to the newest release (`--version v0.4.0` for a specific one): the one the dashboard
offers, read from the same release feed (`SERVERA_RELEASES_URL`, GitHub's list by default), so an
installation on a release candidate gets the next candidate too. Where the feed is out of reach,
the script takes the version of the registry's `latest` image, which only final releases move.
`--check` says which version that is. What happens:

1. the images of the new version are pulled (the script stops if they are not available);
2. the new version's stack definition and upgrade script are taken from its image; when that
   script differs from the installed one, it takes over, so each release upgrades itself;
3. Servera's own database is backed up to
   `/var/lib/servera/upgrade-backups/<time>-before-upgrade.dump` and the backup is checked, and
   the current stack files are kept beside it; the last 10 upgrades are kept;
4. the new stack files are installed, the exact version is pinned in `/opt/servera/.env` and the
   stack restarts. **Apps keep serving**: only the control plane and the agent restart. When a
   release changes the edge (Caddy) itself, the script says so first: the edge restarts and public
   requests are refused for about a second. When a release moves Servera's own database to a
   newer PostgreSQL major, the data is moved too: the control plane stops, the database is dumped,
   every table's rows are counted, the new major starts in its own folder of the `servera-db`
   volume and the dump is restored and counted again; any difference stops the upgrade. The old
   major's folder is not touched, so a failed upgrade goes back to it as it was
   ([ADR 0071](../adr/0071-control-plane-postgres-major-upgrades.md)). Once the new version runs
   well, the old folder can be removed:
   `docker run --rm -v servera_servera-db:/d alpine rm -rf /d/18`;
5. the script waits up to 3 minutes for the control plane to report the new version and for the
   agent to reconnect;
6. if that fails, it restores the database from the backup, puts the previous stack files and
   images back, starts them, and exits with an error explaining what happened.

Dashboard changes made while a failed upgrade was in progress are lost in the rollback; app data is
never touched by upgrades. The dashboard and API are unavailable for the few seconds the control
plane restarts, so upgrade when no deploy is running.

Running the installer again (`install.sh --version …`) does the same.

**From the 0.1.0 release candidates**, run the installer again instead of `upgrade.sh`: their
upgrade script cannot take over the new stack definition.

## Upgrade worker nodes

On each additional node, after the control plane:

```bash
sudo /opt/servera/upgrade.sh --agent-only
```

The agent and the node's stack definition are switched; the agent must reconnect within 3 minutes,
otherwise the previous ones come back. Agents of the previous version keep working with the new
control plane, so nodes can be upgraded one at a time.

**An installation built from source** (`--build`) has no images in a registry: each server builds
its own, Servera's PostgreSQL images included, tagged with the version it was built from. Upgrade
every server, the control plane's first, by running the installer again on each with `--build` and
the same `--ref` (a worker node with its `--join` and `--node-token`). Give a full commit hash rather
than a branch: a branch that moves while the servers build gives them different versions. Until a server is rebuilt, new
databases cannot be placed on it: it does not have the new version's PostgreSQL images, and
Servera's own images are never pulled from a public registry.

## Private images

The release images are public. For a private mirror, create a token that can read it and log in
once on every server:

```bash
echo <token> | sudo docker login <registry> -u <user> --password-stdin
```

(or pass `--registry-user` and `--registry-token` to the installer), and point
`SERVERA_RELEASES_URL` in `/opt/servera/.env` at the mirror's release feed.

## Verifying images

```bash
cosign verify ghcr.io/servera-build/servera-agent:v0.4.0 \
  --certificate-identity-regexp 'https://github.com/servera-build/servera/' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

The installer does this automatically when `cosign` is installed.

## Making a release

1. **Migrations**: CI runs `scripts/check-migrations.sh`, which refuses a migration that would break
   the previous release (dropping or renaming a column, changing its type, making it `NOT NULL`)
   unless it is marked `-- servera:contract <reason>`. Split such a change over two releases:
   add and write both (expand), drop the old one a release later (contract).
2. **Upgrade paths**: run `scripts/upgrade-path-test.sh --from <tag>` for every earlier final
   release. It installs that release on a fresh VM with its own installer, deploys an app, upgrades
   while requesting the app every 200 ms, checks the data, starts the earlier release on the new
   schema, tests the hand-over to a newer upgrade script, an edge restart (the app may go at most
   3 s without an answer, measured from request to request), an edge recreated outside an
   upgrade, and a rollback.
3. **Regression**: `scripts/regression.sh` on the dev stack with node 2 and node 3 runs every
   end-to-end test the release needs, each in the conditions it was written for (two-server tests
   with node 3 out of placement, takeover with all three, a pause for the sign-in limit), and prints
   one summary. The templates run in CI (`templates.yml`, every night and by hand).
4. **Release notes**: rename `## Unreleased` in `CHANGELOG.md` to the version and date, with
   **Upgrade notes** when anyone has to do something. A final release without its section is
   refused; the section becomes the GitHub release notes and the text in Settings → Updates.
5. Tag and push:

```bash
git tag -a v0.4.0 -m "Servera v0.4.0" && git push origin v0.4.0
```

Tags with a suffix (`v0.4.0-rc.1`) become pre-releases and do not move `latest`.

## Testing

- `scripts/upgrade-test.sh` runs against the dev stack: a good upgrade keeps data and writes the
  backup; an upgrade to a version that deletes data and crashes is rolled back and the data is
  restored.
- `scripts/upgrade-path-test.sh` is the full path test above, on a VM (Lima).
- `scripts/vm-install-test.sh` installs on a fresh VM, upgrades and reboots.
