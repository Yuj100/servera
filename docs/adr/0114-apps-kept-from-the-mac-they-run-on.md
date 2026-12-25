# 0114. Apps kept from the Mac they run on

- **Status:** Accepted
- **Date:** 2026-12-23
- **Refines:** [0088 A Mac as a server in one click](0088-a-mac-as-a-server-in-one-click.md),
  [0099 A private installation on your Mac](0099-a-private-installation-on-your-mac.md),
  [0113 Publishing a private installation](0113-publishing-a-private-installation.md)

## Context

On a Mac, Servera runs in a Linux VM. No folder of the Mac is mounted in it, and the helper that runs it
is sandboxed, so an app never had the owner's files. It had the Mac's network, though: Lima gives a VM the
way out of the computer it runs on. A container could open what listens on the Mac's own loopback
(`host.lima.internal`), where development databases and tools often ask for no password, and everything at
home: the router's page, a disk on the network, a printer.

While nobody could reach the apps, that was the owner's own code on the owner's own computer. Published
(ADR 0113), an app answers strangers. One with a hole in it may be made to send requests, or to run what a
stranger wrote, and must not be the way into a home.

## Decision

1. **Closed by default.** What runs in the VM reaches the internet and the other services, and neither the
   Mac nor its network. That holds for Macs that run Servera already: the first start with the new helper
   closes it.
2. **The wall stands in the VM**, as an nftables table of its own (`inet servera_home`) beside Docker's
   rules: new connections to private, link-local and carrier-grade addresses outside the VM's own networks
   are refused, from containers and from the VM. A systemd unit puts it up before Docker starts, so nothing
   that starts with Linux is early; the helper checks it at every start.
3. **What Servera itself needs stays open**: names (DNS), the helper's own way in, and on a Mac that is a
   server of an installation at home, that installation's address. The helper looks every minute where that
   is by now, so a router that gives out new addresses does not cut the server off. A Mac that reaches the
   internet through a proxy keeps it for the VM itself (its installer, Docker's images), not for containers:
   through the proxy an app would reach what the wall keeps it from.
4. **The owner can open it**: *Let apps reach this Mac*, in Settings → This Mac, and in the ⋯ menu of a Mac
   that is a server. It opens and closes while everything runs. It is one switch for the whole Mac.
5. **What cannot be closed is said.** When the wall could not be put up, the setting and the row of the
   server show it, and the helper tries again every minute.
6. **The networks that the Mac is on count as its own, whatever their addresses** (added 2026-12-25). A VPN may
   give out addresses that are not private ones. The helper reads each minute which networks the Mac is on, and
   the wall names them too. What a VPN only routes to, without the Mac having an address there, stays open unless
   it is private: such a route may cover a part of the internet that Servera itself needs. Neither is
   198.18.0.0/15 closed, from which some VPN programs answer every name; only the Mac's own address in it is.

## Alternatives considered

- **Rules on the Mac** (`pf`): they need an administrator, and the helper is sandboxed.
- **Rules per service.** More precise, and a setting on every service that almost nobody needs. The switch can
  grow into one.
- **Left as it was, and written in the guide.** Whoever publishes from home for the first time does not read
  about it first.
- **Another network for the VM.** The virtualization framework's own NAT reaches the Mac and its network as
  well.

## Consequences

- An app that uses a model or a database on the Mac at `host.lima.internal`, and backups to a disk at
  home, need the switch after the update.
- It is a wall around the apps, not around their owner: whoever signs in to the dashboard as an administrator
  runs what they like in the VM. Publishing makes that account worth protecting with a passkey or two-step.
- A hole in Linux or in Apple's virtualization could still lead out of the VM. macOS updates close those.
- A VM set up by hand with Lima (the guide's other way) does not have the wall.
