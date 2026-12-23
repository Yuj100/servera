# Your own computer

Servera runs on Linux: its agent needs the kernel's WireGuard, iptables and Docker's host network.
On a Mac or a Windows PC it runs inside a small Ubuntu virtual machine; on Linux, directly when the
distribution is Ubuntu 24.04 or 26.04, and in a virtual machine otherwise.

| Your computer | How | Checked |
| --- | --- | --- |
| Mac, without any server | **Use This Mac** in Servera for Mac, see below | Apple Silicon |
| Mac, as a server of an installation | One click in Servera for Mac, see below | Apple Silicon, against a development installation |
| Mac (Apple Silicon or Intel) | An Ubuntu VM with [Lima](https://lima-vm.io) or [Multipass](https://canonical.com/multipass) | Lima on Apple Silicon, see below |
| Windows 10/11 | An Ubuntu VM with Multipass or Hyper-V | Not yet |
| Linux, Ubuntu 24.04 or 26.04 | Directly, as on a server ([installation](installation.md)) | Yes (it is the server platform) |
| Other Linux distributions | An Ubuntu VM (Multipass, or your distribution's virtualization) | Not yet |

## Servera on a Mac, without a server

Servera for Mac can make the Mac a whole Servera of its own: your projects run on it, and nobody
else can reach them until you publish them.

1. Open Servera for Mac and click **Use This Mac**.
2. Type the email and password of your account. It is made on this Mac and is nowhere else.
3. Wait a few minutes while Linux is downloaded and Servera is installed. You can close the window;
   it goes on, also after a restart of the Mac. The first time, macOS may ask you to allow **Servera**
   under Login Items.
4. Drop a project folder on the window, or add a repository or a database.

On this Mac an app opens at `http://<app>.localhost:<port>`; **Open** in the app goes there. To open
it to others, [publish it](#publish-it).

**Settings → This Mac** has **Stop** and **Start**, **Keep awake**, and **Remove Servera from This
Mac…**, which deletes every project on it. A published Mac first closes its addresses and removes what
it made at Cloudflare. Where it cannot, without internet for one, it says what would stay there and asks
again.

What to know:

- **This Mac has the only copy** of your projects and their data. Set up copies elsewhere (Settings →
  Backups) before you keep anything on it that you would miss. The keys that open those backups are
  also in the Mac's keychain, as "Servera on this Mac: recovery keys".
- It runs while you are logged in and the Mac is awake. A closed laptop sleeps, whatever Keep awake
  says.
- It takes half of the Mac's CPUs, a quarter of its memory (16 GB at most) and up to 100 GB of its disk,
  which grows as it is used. **Settings → This Mac → Change…** gives it more or less; the disk only
  more. Its projects are off for the minute that takes.
- An app that sends visitors to its own `https://` address, and links to files in a bucket, do not
  open while it is private.
- A Mac is either a Servera of its own or a server of another installation, not both.

### What your apps can reach

Your apps run in a Linux of their own inside the Mac. None of the Mac's folders is in it. They reach the
internet and each other, but not the Mac's other programs and not your home network: a stranger who finds
a hole in a published app does not get from it to your router, your disk on the network or a database you
have open on the Mac.

- An app that needs one of them, such as a local model (at `host.lima.internal`), or backups on a disk at
  home: turn on **Settings → This Mac → Let apps reach this Mac**. It counts for every app on it.
- Whoever signs in to your dashboard as an administrator can run what they like in that Linux and see
  everything in it. Before you publish, add a passkey or two-step to your account.
- Keep macOS and Servera up to date: no program is without faults.

Why it is built so: [ADR 0114](../adr/0114-apps-kept-from-the-mac-they-run-on.md). Servera for Mac has this
from 1.7.

### Publish it

**Publish…** opens your apps and the dashboard to everyone, at the free name your Servera has, such as
`k7f3q.servera.run`, or at a domain of yours. It is in **Settings →
Domains** and at an app's addresses (**Settings → Networking**). Visitors come through a tunnel in your
own Cloudflare account, so it works behind any router and on lines that let nobody in, such as
Starlink. Nothing passes through servers of the Servera project.

You need a [Cloudflare account](https://dash.cloudflare.com/sign-up). A free one is enough, without a
domain and without a card.

1. Click **Publish…**, then **Create one in Cloudflare**. Cloudflare's form for a token opens with
   everything it needs chosen: click **Continue to summary**, create the token and copy it. Paste it in
   Servera and click **Continue**.
2. Look at what opens: the dashboard at `k7f3q.servera.run`, an app at `web-shop.k7f3q.servera.run`. If you
   have domains at Cloudflare, choose one instead to open at `servera.example.com` and
   `web-shop.example.com`. Click **Publish**.
3. Wait until it says **Published**. A new address takes one to three minutes.

An app you add later opens by itself, at its own address.

- Apps that are told their own address, or another's (`SERVERA_PUBLIC_DOMAIN`, a bucket's `ENDPOINT`), are
  deployed again by themselves. An address you typed into a variable is yours to change.
- An app that is only for your project's team: its address's **⋯ → Only This Project's Team**.
- A name of your domain that already has a record at Cloudflare is left alone, and the dialog names it.
- **Stop Publishing…** in Settings → Domains makes it private again: the addresses are the ones of
  before, and what Servera made at Cloudflare is removed.
- At the free name, a free Cloudflare account answers 100,000 requests a day, for all your addresses
  together, and has room for 100 of them. After that it says so until midnight UTC. Your own domain has
  neither limit.
- Published at the free name, an app can have a domain of yours besides: add it to the app and create the
  CNAME record it shows. The DNS can be anywhere; a domain without anything before it
  (`example.com`) has to be at Cloudflare, in the same account.
- To go from the free name to your own domain for everything: **Stop Publishing…**, then **Publish…** at
  the domain.
- The limits of a [tunnel installation](installation.md#a-first-server-with-no-public-address-cloudflare-tunnel)
  hold: HTTP only (no TCP proxies), one server, 100 MB per upload on Cloudflare's free plan.
- The Mac has to be awake to serve. While it is not, visitors see "Not connected right now".

What Servera makes in your account, all named `servera-…`: a tunnel, and for the free name a Workers VPC
service, a Worker and a Pages project. How they work together:
[ADR 0113](../adr/0113-publishing-a-private-installation.md).

### Your AI agent on this Mac

An agent on the same Mac deploys here like on any other Servera. In the app, open **Settings → You →
Agents and Tokens**, click **Copy Prompt** and paste it into Claude Code, Cursor or another agent. It
installs the `servera` command with its [MCP server](mcp.md) from this Mac's own Servera and shows a
code; click **Enter Code** in the app, type it and allow it. Nothing is opened to the internet for this.

How it works, and why: [ADR 0099](../adr/0099-a-private-installation-on-your-mac.md).

## A Mac as a server, in one click

Servera for Mac makes the Mac you use it on a server of an installation you administer: its CPUs,
memory and disk run services, and they answer on the installation's domains through its public
servers. Nothing to install or type.

1. In Servera for Mac, open **Servers**, press **Add Server** and choose **This Mac**.
2. Choose how much of the Mac the server may take: CPUs, memory and disk (the disk fills only as it
   is used). Leave **Keep this Mac awake** on unless it is a laptop you carry.
3. Click **Use This Mac**. The first time, macOS lists **Servera** under Login Items: its helper,
   Servera Host, runs the server and starts it when you log in. If macOS asks you to allow it, the
   Servers page says so and opens Login Items.

The first setup downloads Ubuntu and takes a few minutes; the page shows each step. The Mac then
appears in the list of servers, **behind a router**: it takes no traffic from the internet itself,
and it runs only what you move to it (a service's **Settings → Scale → Server**). Its services stay
on it, and wait for it while it is off.

- In its ⋯ menu, **Stop** shuts its VM down and **Remove…** takes it out of the installation and
  deletes the VM; **Start** brings a stopped one back. A server that still runs services or holds
  volumes cannot be removed: move them away first.
- It needs an installation with at least one server with a public address, which takes the traffic
  ([Several servers](servers.md#a-machine-behind-a-router)). An installation that runs through a
  Cloudflare Tunnel is one server, so it cannot take this Mac.
- The VM has no access to the Mac's GPU. A service that needs a local model can reach one running on
  macOS itself at `host.lima.internal`, once **Let Services Reach This Mac** is on in its ⋯ menu:
  otherwise services reach neither the Mac nor its network.
- To create something there from the start, pick the server: `servera add … --server <name>`, or
  tell an agent "on my Mac" ([MCP](mcp.md)); in the API, `nodeId` when creating a service or a
  template's services.
- Everything the server stores is in Servera Host's container
  (`~/Library/Containers/build.servera.vm`), and **Remove** deletes it.

How it works, and why: [ADR 0088](../adr/0088-a-mac-as-a-server-in-one-click.md).

## A Mac, with Lima

To run it without the app:

Lima installs without an administrator password (`brew install lima`) and runs Ubuntu with Apple's
own virtualization. Multipass works the same way once installed, but its installer asks for one.

1. Create and start the VM. Servera needs 2 GB of RAM and 20 GB of disk; give it room for your apps.
   The VM's ports 80 and 443 appear on your Mac as 8081 and 8444, so nothing already on your Mac's
   port 80 is in the way:

   ```yaml
   # servera.yaml
   base: template:ubuntu-24.04
   cpus: 4
   memory: 6GiB
   disk: 40GiB
   vmType: vz
   mounts: []
   portForwards:
     - guestPort: 80
       hostPort: 8081
     - guestPort: 443
       hostPort: 8444
     - guestPortRange: [1, 65535]
       ignore: true
   ```

   ```bash
   limactl create --name servera servera.yaml && limactl start servera
   ```

2. Install Servera inside it. For a try on your own Mac, `*.localhost` names need no DNS:

   ```bash
   limactl shell servera -- bash -c 'curl -fsSL https://get.servera.build | sudo bash -s -- \
     --panel-domain servera.localhost --apps-domain servera.localhost --tls none --yes'
   ```

   Open the link it prints with the port added: `http://servera.localhost:8081/setup#token=…`.
   Apps are at `http://<service>-<project>.servera.localhost:8081`.

3. Start it with your Mac: `limactl autostart enable servera`.

Measured on an Apple Silicon Mac (v0.1.0-rc.30): the VM was ready in about two minutes; the
installer took 62 seconds; Servera used about 0.8 GB of memory and 4.4 GB of disk before any app;
the Excalidraw template was live 5 seconds after it was added; after the VM was stopped and
started again (as when the Mac restarts), its app answered 9 seconds after the VM was up.

## Reaching it from the internet

A VM on your computer sits behind the computer and your router. Two ways to serve real domains from
it, both from the release after v0.1.0-rc.30:

- **It joins an installation that has a public server** (a small VPS is enough): the public server
  takes the traffic, and the VM runs what you move to it. Install with
  `--join … --no-public-address` ([Several servers](servers.md#a-machine-behind-a-router)).
- **It is the whole installation**, reached through a Cloudflare Tunnel: `--tunnel`, with your
  domain on Cloudflare ([installation](installation.md#a-first-server-with-no-public-address-cloudflare-tunnel)).

## What to know

- **A computer that sleeps stops serving.** The VM pauses with the Mac; its apps answer again when it
  wakes. On a server that joined an installation, its services wait for it instead of moving
  elsewhere, and a notification says they are down. A Mac that should serve all day needs sleep off
  (System Settings → Energy) or a desktop Mac.
- **Its disk is your computer's disk.** The VM's disk grows as apps write to it, up to its size;
  `limactl delete servera` gives it all back.
- **Backups still matter.** Set up copies elsewhere (Settings → Backups): a laptop is lost or
  replaced more easily than a server.
