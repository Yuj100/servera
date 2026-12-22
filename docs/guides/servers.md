# Running Servera on several servers

Start with one server; add more whenever you need capacity or want to separate workloads. Design
details: [ADR 0011](../adr/0011-multi-node.md).

## Adding a server

1. Prepare a fresh Ubuntu 24.04/26.04 server. It needs:
   - UDP **51820** reachable from your other Servera servers (the encrypted mesh),
   - TCP 80/443 if you want it to serve traffic directly.
2. **Servers → Add Server** (with one server: in its menu, or the **+** of the bar), choose **Server**
   and press **Add**. Copy the command: it is shown only once.
3. Run it on the new server:
   ```bash
   curl -fsSL https://servera.example.com/install.sh -o install.sh && \
     sudo bash install.sh --join https://servera.example.com --node-token srvnode_...
   ```
4. Within a minute the dialog says that it has joined. All servers connect to each other over
   WireGuard automatically.

If you reinstall the server, or did not keep its command, use **New Join Command…** in its menu and
run that one.

## A machine behind a router

A computer at home or in an office (a mini PC, a Raspberry Pi, a box with a GPU or a large disk, an
Ubuntu VM on a Mac) can join too, with nothing opened on its router. Design:
[ADR 0085](../adr/0085-servers-without-a-public-address.md).

1. **Servers → Add Server**, choose **Computer** and press **Add**. The command ends with
   `--no-public-address`.
2. Run it on the machine (Ubuntu 24.04/26.04, amd64 or arm64). It only needs to reach the internet:
   it connects out to your public servers, and they answer over the same connection.
3. Move services to it from their **Settings → Scale → Server**. Domains keep pointing at your
   public servers, whose edges forward the traffic over the encrypted network.

What is different about it:

- **It runs only what you move to it.** New services, replicas, standbys and the services of a lost
  server never land there on their own.
- **Nothing moves off it.** While it is off, its services are down and a notification says so; they
  run again when it is back. A service with replicas on public servers keeps serving from those.
- **It does not vote** on automatic takeover and holds no standby.
- **No TCP proxy** for a service on it: a TCP proxy is published on the service's own server.
- **Two such machines** reach each other through one of your public servers.

If a server says **Cannot reach** and the name of another, the encrypted network has not connected the
two for five minutes: UDP may be blocked where the machine is, or a machine behind a router joined
without `--no-public-address` (join it again with the flag).

## How work is placed

- New services go to the online server with the most free memory.
- A service stays on its server across deployments.
- A service with a volume (databases) always runs on the server that holds the volume.
- A server that **takes no new services** keeps the ones it has (**Stop Taking New Services** in its
  menu).
- The **replicas** of a service without a volume go to different servers: the second replica to the
  least loaded server that runs none yet, and so on; they share a server only when there are more
  replicas than servers. **Server**, under the service's Settings → Scale, names the ones they run on. A
  service with a volume runs one replica.

## Services on different servers

Services of an environment keep finding each other by their private names
(`postgres`, `postgres.servera.internal`, and `postgres.railway.internal` in a project imported
from Railway) wherever they run. Between
servers, traffic goes through the WireGuard mesh. On every server, each service's address holder owns
its names and forwards to its replicas wherever they run
([ADR 0028](../adr/0028-stable-service-addresses.md)), so moving a service to another server changes
nothing for its clients: same name, same address. TCP and UDP both work between servers. A new
service's name resolves on every server of its environment as soon as the service is created, before
its first container starts, wherever that container runs.

Projects stay isolated between servers too: a server accepts mesh traffic into an environment's
network only from the same environment on the others.

## Domains

When the dashboard moves to another name, the other servers check it and reconnect there on their own
([Moving to another domain](moving-domains.md)).

Every server's edge proxy serves every domain and forwards to the servers that run the service's
replicas. Point DNS at any server, or at several for redundancy: a domain whose records all point at
one server is down while that server is, wherever its service runs.

## Outbound address

Apps reach the internet from the public address of the server they run on: it stands beside the
server's name under **Servers**, and pressing it copies it. An API that accepts only known addresses
needs that address:

- A service stays on its server across deployments, so its outbound address stays too.
- A service with a volume never moves on its own. One without can move when its server is lost, and
  its replicas spread across servers: give the API every server's address, or keep that service to
  one replica.
- Settings → Scale → **Server** puts a service on the server whose address you gave. From a terminal:
  `servera service move --server <name>`; agents use the MCP tool `move-service`.

A shared outbound address for services on several servers (a NAT gateway or floating IP your
provider offers) is set up at the provider, outside Servera.

## Images on several servers

A service built on one server has its image copied to a second one over the mesh, so the image
survives the loss of the server that built it and a move does not need to build again. The receiver
loads a copy only after its SHA-256 matches the sender's. The deploy log says where the copy went;
a copy that fails is a warning and does not affect the deployment. Images from registries are not
copied: each server pulls them by digest. Design: [ADR 0031](../adr/0031-surviving-a-node-loss.md).

Servers of different processors can share an installation (a Mac, which is `arm64`, beside an
`amd64` VPS). A built image is copied only to servers of the processor it was built for; elsewhere
the same commit or upload is built again. An image from a registry runs where it has a build for
the server's processor: Servera's own images (Postgres, the edge, the agent) have `amd64` and
`arm64` builds, and an image with only one says so before anything starts
([ADR 0089](../adr/0089-moves-that-cannot-fail-halfway.md)).

## Disk: old images

Every deploy of a service Servera builds leaves an image, and with several servers a copy on a
second one. Every 6 hours each server removes the built images no longer needed: it keeps those of
deployments that run or are on their way, anything younger than 24 hours
(`SERVERA_IMAGE_GC_MIN_AGE`), and the last three deployments of each service that went live. An
image a container uses, even a stopped one, is never removed; images pulled from registries and
Servera's own images are not touched. **Free Up Space** in a server's menu does it now, together with
the [volumes nobody can put back](volumes.md#deleting-a-volume), and says how much came free
(`POST /api/v1/system/image-gc` does it on every server; installation owner).

## Moving a service

Service → Settings → Scale → **Server**: choose another one. It says there what the move does, and
why a server cannot be chosen.

- **Without a volume:** the live deployment runs again on the target server, unchanged: its image is
  copied there over the mesh (nothing is rebuilt) and settings you have not deployed yet stay
  pending. Traffic switches without downtime. If no online server holds the image, the same
  commit or upload is built again on the target.
- **With a volume:** the move runs in the background, on a deployment of its own whose status is
  **Moving** and whose detail says each step, with the copy's progress as a bar in the dashboard and
  the apps ([ADR 0090](../adr/0090-a-move-shows-its-steps.md)). A backup is taken (databases), the
  image is copied ahead, the service stops, the volume is streamed directly to
  the target over the mesh, checked with SHA-256, and the service starts there. If anything fails,
  the service restarts on its old server with its untouched volume, also when it fails to start on the
  target after the copy. The old copy stays on the previous server for a day, so moving back within it
  overwrites that copy, and is then removed
  ([ADR 0039](../adr/0039-removing-deleted-volumes.md)). Moving back to it a service that has not
  run since it moved takes no backup and no copy: that copy is current.

Before anything stops, the target is asked for the service's image and must be able to run it, and
must have room for the data; otherwise the move is refused with the reason, and nothing changes. An
app starts there with what it ran; settings you have not deployed yet stay pending. A database on an older image
of Servera's own (one built on a server of an installation once built from source, which only that
server has) moves onto this release's build of the same PostgreSQL major, as **Update** in Settings →
Database would, when the target can run that
([ADR 0089](../adr/0089-moves-that-cannot-fail-halfway.md)).

A server at home may lose its connection during the copy: the copy goes on between the servers, and
the move with it once the server is back. A move that failed halfway can be tried again.

Downtime is the time to copy the volume. Between servers with different processors (an Apple
computer and an x86 server) an app's image is built again on the target, and that time adds to it.
A bucket's files stay on the server that runs Servera.

## When a server is lost

Design: [ADR 0031](../adr/0031-surviving-a-node-loss.md).

1. **After about 45 seconds** of silence (a server that lost power never closes its connection),
   the control plane treats the server as disconnected. From **15 seconds** of silence its replicas
   already receive no traffic where the service has replicas on other servers; requests sent to them
   in those first seconds can fail.
2. **After 3 minutes** disconnected (`SERVERA_NODE_LOST_AFTER` in `/opt/servera/.env`, at least
   `30s`; `off` turns this off), the server is **lost**. Every service without a volume that ran on it
   runs again on the servers that are left: the same image (from the copy another one keeps) and the
   same settings, nothing rebuilt. A notification lists what moved where.
3. **Services with a volume stay**: their data is on that server. The notification names them; bring
   the server back, or restore their latest backup into the service on another one.
4. **When the server comes back**, it removes its old copies of the services that moved. Nothing moves
   back on its own: move services back when you want them there.

Nothing is moved while a server is being upgraded from Settings → Updates, or in the first minutes
after the control plane starts. If the server that runs the control plane is lost, nothing can be
decided: the others keep running their services until it is back.

## Maintenance: emptying a server

**Move Services…** in a server's menu: it takes no new services from then on, and every service
without a volume is deployed on the other servers. The ones with a volume are listed, each leading to
where it is moved; move them one by one (or leave them during a short maintenance). Press **Take New
Services** when the server is back.

A server can be removed (**Remove…** in its menu) once it runs no services and holds no volumes.
The question names what goes with it: the backups that are nowhere else, and what can then no longer be
put back.

## Testing locally

```bash
scripts/dev-node.sh up        # adds a simulated second server (Docker-in-Docker) to the dev stack
NODE_NAME=home1 BEHIND_ROUTER=1 scripts/dev-node.sh up  # a server behind a router of its own (NAT)
scripts/multinode-test.sh     # routing between servers, private names, isolation, volume move, drain
scripts/image-copy-test.sh    # image copies, moves and drains without rebuilding
scripts/replica-spread-test.sh  # replicas on both servers, by domain and private name, restart, drain
scripts/node-loss-test.sh     # the second server loses power under load; what keeps answering, what moves
scripts/image-gc-test.sh      # old built images removed on both servers; what must stay, stays
scripts/volume-gc-test.sh     # deleted volumes and moved copies removed a day later; live ones stay
scripts/dev-node.sh down      # removes it
NODE_NAME=node3 scripts/dev-node.sh up   # a third server, for automatic takeover (ADR 0033)
scripts/takeover-test.sh      # automatic takeover on three servers
```

The servers reach each other on their mesh addresses (volume and image transfers, the voters of
automatic takeover): the mesh firewall lets the other servers' mesh addresses in, also through a
host firewall such as the installer's ufw, and nothing else from the mesh.

After rebuilding `servera-server` locally, run `scripts/dev-node.sh up` again: the simulated server
connects to the control plane's container by its address, which changes when the container is recreated.
