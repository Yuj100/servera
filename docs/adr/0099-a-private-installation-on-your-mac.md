# 0099. A private installation on your Mac

- **Status:** Accepted
- **Date:** 2026-12-21
- **Refines:** [0088 A Mac as a server, in one click](0088-a-mac-as-a-server-in-one-click.md), [0094 A free name for every installation](0094-a-free-name-for-every-installation.md), [0097 The public door](0097-the-public-door.md), [0098 From your own computer to a server](0098-from-your-computer-to-a-server.md)

## Context

The journey of ADR 0098 begins with a person who has no server. Until now a Mac could only join an
installation that already ran elsewhere, or be set up by hand in a terminal, and every installation
was public from its first minute: it asked for DNS records and certificates before there was
anything to show.

On a computer at home that is the wrong order. Nothing should be reachable until its owner
publishes it, and the addresses should be the ones it will have then.

## Decision

1. **The app makes a whole, ordinary installation** in the helper's VM (ADR 0088) with the ordinary
   installer, `install.sh --private --node-name <name>`. There is no second kind of installation to
   keep working: moving, upgrading and backing up are the ones every server has.
2. **Private is the door `none`** (ADR 0097), stored when the installation first starts. While it
   is, no certificate is asked for, no address is published, the edge listens on the VM's loopback
   only, and what needs the outside (a TCP proxy, another server, a Git webhook, an invitation) is
   refused with that reason instead of failing later.
3. **The free name is held, not pointed.** `POST /v1/hold` at the names service gives a name and its
   key without any DNS record; renewing keeps it. So an app's address is known from the start, and
   publishing changes where it leads, not what it is called.
4. **On the computer itself every address opens under `.localhost`**, which browsers resolve to the
   computer without DNS: `shop.k7f3q.servera.run` at `http://shop.localhost:<port>`. The edge serves
   these as further names of the same routes, and the API gives them as `localHostname`.
5. **The VM is the only copy, and is treated so.** A mark beside its disk says that it holds an
   installation, whatever happens to the helper's own state. A VM with a mark is never deleted
   except by **Remove**, typed out by a person. One without a mark is started and looked into first,
   and kept when that fails. Lima's own protection is on as well.
6. **Setting up can be cut off anywhere.** Each step looks whether it is done before doing it; the
   download goes on where it stopped, the installer keeps the name it was given, and the helper
   carries on by itself after a restart. The app only watches: it can be closed.
7. **The Mac's ports are not fixed.** The dashboard and the apps are forwarded to two free ports on
   the Mac's loopback. When another program has one of them at a start, the helper takes the next,
   and the app follows. The app sends its token to that port only while the helper says that its own
   VM answers there.

The keys an installation needs to read its backups are in the VM, so the app keeps a copy in the
Mac's keychain.

## Consequences

- `SERVERA_PUBLIC_DOMAIN` and the generated variables already carry the public name. An app that
  redirects to its own `https://` address does not open until it is published.
- Presigned bucket links do not open in the Mac's browser while private; services in the VM reach the
  bucket under its real name.
- The installation runs while its owner is logged in and the Mac is awake. A closed laptop sleeps.
- The names service must know `/v1/hold` before an installer that uses it is released.

## Alternatives considered

- **A light mode of its own** (SQLite, no VM, Docker Desktop): faster to start, but a second product
  whose projects would have to be converted to move to a server.
- **Certificates for `.localhost` from a local authority:** it asks for an administrator password and
  changes what the Mac trusts, for nothing a private address needs.
- **A public address from the first minute:** the address is claimed before its owner decided to
  publish, and an unfinished app is on the internet.
- **Asking for a name only when publishing:** every address, variable and callback an app was set up
  with would change at that moment.
