# Your own computer

Servera runs on Linux: its agent needs the kernel's WireGuard, iptables and Docker's host network.
On a Mac or a Windows PC it runs inside a small Ubuntu virtual machine; on Linux, directly when the
distribution is Ubuntu 24.04 or 26.04, and in a virtual machine otherwise.

| Your computer | How | Checked |
| --- | --- | --- |
| Mac, without any server | **Use This Mac** in Servera for Mac, see below | Apple Silicon |
| Mac, as a server of an installation | One click in Servera for Mac, see below | Apple Silicon, against a development installation |
| Mac (Apple Silicon or Intel) | An Ubuntu VM with [Lima](https://lima-vm.io) or [Multipass](https://canonical.com/multipass) | Lima on Apple Silicon, see below |
| Windows 11 or 10 | Ubuntu in WSL2, see [below](#a-windows-pc-with-wsl2) | Windows 11 Home |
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
  hold: HTTP only (no TCP proxies), 100 MB per upload on Cloudflare's free plan.
- The Mac has to be awake to serve. While it is not, visitors see "Not connected right now". When
  that is no longer enough, [move to a server](#from-your-computer-to-a-server).

What Servera makes in your account, all named `servera-…`: a tunnel, and for the free name a Workers VPC
service, a Worker and a Pages project. How they work together:
[ADR 0113](../adr/0113-publishing-a-private-installation.md).

### Your AI agent on this Mac

An agent on the same Mac deploys here like on any other Servera. In the app, open **Settings → You →
Agents and Tokens**, click **Copy Prompt** and paste it into Claude Code, Cursor or another agent. It
installs the `servera` command with its [MCP server](mcp.md) from this Mac's own Servera and shows a
code; click **Enter Code** in the app, type it and allow it. Nothing is opened to the internet for this.

How it works, and why: [ADR 0099](../adr/0099-a-private-installation-on-your-mac.md).

## From your computer to a server

What you started on your computer can move to a rented server as it is: Servera with your account,
every project, and the addresses. Your computer can be switched off afterwards.

You need a server with Ubuntu 24.04 or 26.04, a public IPv4 address and room for your projects. If
its provider has a firewall, let in **TCP 80, TCP 443 and UDP 51820**. On a Mac, update Servera for
Mac to its newest version first and open it once.

> **A private Servera does not stay private.** Once it runs on the server, the dashboard and your apps are
> open to everyone at your free name, such as `k7f3q.servera.run`. Before you move, turn on two-step
> sign-in, and set what only your team may open to **Only This Project's Team**. Add a passkey after
> the move: one made on your computer works only at its address there.

1. **Add the server.** **Servers → Add Server**, type its public IPv4 address and a name, and click
   **Add**. Copy the command, which is shown only once, and run it on the server as root. Your
   computer connects to the server from inside, so nothing is opened on your router, but the
   computer has to be awake. Nothing is published by this yet.
2. **Move Servera.** When the dialog says that the server has joined, click **Move Servera Here…**,
   or do it later from the ⋯ menu of the server's page. The dashboard is away for a moment, some 15
   seconds in our tests plus the time the last copy takes; your apps go on. What goes over, and what
   happens if it fails: [Moving Servera to another
   server](servers.md#moving-servera-to-another-server).
3. **Let the address follow.** That happens by itself, and the new server's page shows how far it is:
   - **A free `servera.run` name stays the same.** The new server gets a certificate for it first,
     then the name leads there. Until then visitors come in the way they did. If you had published
     at that name, the limits of the free Cloudflare account no longer apply, and what Servera made
     there is removed.
   - **A domain of yours, published through Cloudflare,** keeps its tunnel, and the tunnel now ends
     at the new server.
4. **Move the projects.** On your computer's page under **Servers**: **⋯ → Move Services…**. Each
   service with data is away while its data is copied, which takes as long as your line at home
   needs to send it ([Emptying a server](servers.md#emptying-a-server)). If the server has another
   processor than your computer, your apps are built again there.
5. **Look around.** Open the dashboard at its address, and an app or two. Set up copies elsewhere
   (Settings → Backups), and keep a copy of the server's `/opt/servera/.env` outside it.
6. **Remove the computer.** Its page offers that once everything has moved. On a Mac, use **Settings
   → This Mac → Remove Servera from This Mac…**, which also deletes the Linux in it. Then switch it
   off, or keep it as one more server.

Until you remove it, the computer goes on answering at the address it had there, and passes that on
to the new server.

How it works, and why: [ADR 0115](../adr/0115-moving-the-home.md).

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
  ([Several servers](servers.md#a-machine-behind-a-router)). An installation that runs on a computer or
  through a Cloudflare Tunnel can take this Mac once Servera itself has
  [moved to such a server](#from-your-computer-to-a-server).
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

## A Windows PC, with WSL2

WSL2 is part of Windows, the Home edition too, and runs Ubuntu in a small virtual machine. These steps
make the PC a whole Servera of its own. To add it to an installation you have, see [the PC as a
server](#the-pc-as-a-server-of-an-installation).

Ports 80, 443 and 8080 of the PC have to be free. Docker Desktop can stay, but not a container of it
that is published at one of them.

Type the commands in PowerShell. If the PC has no WSL yet, first run `wsl --install --no-distribution` in
a PowerShell opened as administrator and restart Windows. If yours does not know `--name`, run
`wsl --update`.

1. Install an Ubuntu for Servera alone. The size is the most it may take of your disk; it starts at 1.3 GB
   and grows as it is used.

   ```powershell
   wsl --install Ubuntu-24.04 --name Servera --vhd-size 100GB --no-launch
   ```

2. Keep Windows' files and programs out of it. By default WSL opens all of drive C: in there.

   ```powershell
   wsl -d Servera -u root -- sh -c "printf '[boot]\nsystemd=true\n\n[automount]\nenabled=false\n\n[interop]\nenabled=false\nappendWindowsPath=false\n' > /etc/wsl.conf"
   wsl --terminate Servera
   ```

3. Install Servera inside it. `*.localhost` names need no DNS:

   ```powershell
   wsl -d Servera -u root -- bash -c "curl -fsSL https://get.servera.build | bash -s -- --panel-domain servera.localhost --apps-domain servera.localhost --tls none --no-firewall --yes"
   ```

   `--no-firewall` belongs there: the firewall would hold for your other distributions and Docker Desktop
   too, as they all share one network.

4. Keep it running. Ubuntu stops about 15 seconds after the last program that uses it, and Servera with
   it. This task holds it open without a window, each time you sign in to Windows, and needs no
   administrator:

   ```powershell
   $action = New-ScheduledTaskAction -Execute conhost.exe -Argument '--headless wsl.exe -d Servera --exec sleep infinity'
   $trigger = New-ScheduledTaskTrigger -AtLogOn -User "$env:USERDOMAIN\$env:USERNAME"
   $settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -ExecutionTimeLimit 0
   Register-ScheduledTask -TaskName Servera -Action $action -Trigger $trigger -Settings $settings
   Start-ScheduledTask -TaskName Servera
   ```

5. Open the link that step 3 printed, `http://servera.localhost/setup#token=…`, and create your account.
   Apps are at `http://<service>-<project>.servera.localhost`.

To stop it, start it again, and remove it:

```powershell
wsl -d Servera -u root -- systemctl poweroff   # stops it, databases closed properly
Start-ScheduledTask -TaskName Servera          # starts it again
```

```powershell
Unregister-ScheduledTask -TaskName Servera -Confirm:$false
wsl --unregister Servera                       # deletes every project and its data, and does not ask
```

What it set up in the network that WSL's distributions share goes away with the next restart of Windows.

What to know:

- **It runs while you are signed in and the PC is awake.** After a restart of Windows it starts when you
  sign in, not before. After sleep it goes on by itself.
- **Stop it before you restart Windows,** with the command above. Windows does not wait until Servera's
  databases are closed. In our test they recovered by themselves and no row was missing.
- **`wsl --shutdown` stops it too.** Start it again with the command above.
- **Only this PC opens it.** Other devices in your network do not reach the dashboard or the apps. For
  that, see [Reaching it from the internet](#reaching-it-from-the-internet).
- **Your apps are not kept from the rest of the PC's network,** as they are on a Mac. They reach what your
  other distributions and Docker Desktop publish for everyone, such as a database started with
  `-p 5432:5432`. Start it with `-p 127.0.0.1:5432:5432` and they do not. Nothing in Servera keeps them from
  your home network either, so do not open an app to the internet that you do not trust.
- **The disk is drive C:.** Servera sees the size from step 1, not what is free on the PC, so keep an eye on
  that yourself. To make it larger, stop it, run `wsl --shutdown` (which stops Docker Desktop and your other
  distributions as well), then `wsl --manage Servera --resize 150GB`.
- **Memory** is for all distributions together: half of the PC's, unless you set another limit in
  [`.wslconfig`](https://learn.microsoft.com/windows/wsl/wsl-config#wslconfig).

Measured on a laptop with Windows 11 Home and 16 GB of memory, with Docker Desktop beside it (WSL 2.7.3,
v0.1.0-rc.53): Ubuntu was there in 27 seconds and the installer took 72; the Excalidraw template was live 10
seconds after it was added; with it and a PostgreSQL, 4.7 GB of disk and 1.3 GB of memory were in use;
stopped and started again, its app answered after 5 to 7 seconds. After a restart of the whole PC it was
back about 20 seconds after signing in, and after almost 6 minutes of sleep it answered at once. Not checked
yet: Windows 10, a PC that had no WSL before, hibernation, the older kind of sleep (S3), and sleep for a
whole night or on battery.

### The PC as a server of an installation

Like any [machine behind a router](servers.md#a-machine-behind-a-router), the PC can run a part of an
installation that has a public server. Nothing has to be free on it: it uses none of the ports 80, 443 and
8080.

Do the steps above, with this in place of step 3: in the dashboard, open **Servers → Add Server**, choose
**Computer**, press **Add** and copy the command. Run it in the Ubuntu, with `--no-firewall --yes` added at
its end:

```powershell
wsl -d Servera -u root -- bash -c "<the command> --no-firewall --yes"
```

An app you move to it answers at its domain through the public server, and reaches databases on the other
servers by their private names.

## Reaching it from the internet

A VM on your computer sits behind the computer and your router. Two ways to serve real domains from
it, both from the release after v0.1.0-rc.30:

- **It joins an installation that has a public server** (a small VPS is enough): the public server
  takes the traffic, and the VM runs what you move to it. Install with
  `--join … --no-public-address` ([Several servers](servers.md#a-machine-behind-a-router)).
- **It is the whole installation**, reached through a Cloudflare Tunnel: `--tunnel`, with your
  domain on Cloudflare ([installation](installation.md#a-first-server-with-no-public-address-cloudflare-tunnel)).

Either way, everything can [move to a server](#from-your-computer-to-a-server) later.

## What to know

- **A computer that sleeps stops serving.** The VM pauses with the Mac; its apps answer again when it
  wakes. On a server that joined an installation, its services wait for it instead of moving
  elsewhere, and a notification says they are down. A Mac that should serve all day needs sleep off
  (System Settings → Energy) or a desktop Mac.
- **Its disk is your computer's disk.** The VM's disk grows as apps write to it, up to its size;
  `limactl delete servera` gives it all back.
- **Backups still matter.** Set up copies elsewhere (Settings → Backups): a laptop is lost or
  replaced more easily than a server.
