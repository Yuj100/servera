# 0115. Moving the home

- **Status:** Accepted
- **Date:** 2026-12-23
- **Supersedes:** points 1 to 3 of [0098 From your own computer to a server](0098-from-your-computer-to-a-server.md)
- **Refines:** [0085 A server behind a router](0085-servers-without-a-public-address.md), [0089 Moves that cannot fail halfway](0089-moves-that-cannot-fail-halfway.md), [0095 Moving the installation's domains](0095-moving-the-installations-domains.md), [0113 Publishing a private installation](0113-publishing-a-private-installation.md)

## Context

The home is the server Servera itself runs on: the dashboard, its database, the secrets, uploads and
buckets. Services move between servers; the home did not. Two people run into this:

- Someone with a small server rents a larger one, adds it, moves every project, and cannot switch the
  small one off, because Servera is still on it.
- Someone started on their own computer and rents a server. An installation on a computer refuses
  other servers altogether, because they could not reach it.

ADR 0098 wanted the home moved over SSH, before the server ever joined. That needs a key to the
server, which Servera does not have, and does not fit the first case, whose server has joined already
and runs projects.

## Decision

**The home moves to a server that has joined.** Both cases are the same move; they differ in how the
server joins and in what happens to the addresses.

### 1. One program moves it, one line decides

A program of its own on the old home drives the move (`servera-mover`, from the agent's image, like
the upgrader of ADR 0022); one on the new server answers it (`servera-receiver`). They talk over the
mesh, always opened from the old home, with a token of their own. Both hold the upgrade lock, which
`upgrade.sh` and `install.sh` take as well, so that no update and no move run together.

| Step | What happens | Servera | Cut or restarted here |
|---|---|---|---|
| Check | versions, room, ports, processor, reach from outside, work a stop would break | runs | nothing happened |
| Prepare | images; a trial copy of the database is restored and counted; uploads and the buckets' files are copied ahead, again and again until little is left | runs | goes on where it was |
| Hold | nothing long starts; what runs may end | runs | runs on |
| Switch | the control plane steps aside, then the storage stops; the last copy; everything is compared; the new control plane stands ready and waits | a page says so | the old home runs again by itself |
| **Retire** | one file is written on the old home | | before it: the old home. After it: the new one |
| Start | the new control plane is let go | | tried until it answers |
| Follow | the old home becomes an ordinary server | runs on the new home | goes on where it was |

**The control plane has modes**, chosen from files in its data directory before it touches the
database. Its container is the same in all of them, so whatever starts it (a person, Docker after a
power cut, an update) starts the right one:

- *Run:* none of the below.
- *Moving:* the mover holds a file lock. The control plane answers with a page (and 503 with
  Retry-After) and waits. A lock ends with its holder, so a power cut or a crashed mover leaves
  nothing that has to be undone: the control plane runs again without the mover's help.
- *Waiting:* `waiting.json`, on the new server. It has opened the database, unsealed a secret and
  bound its ports, so what could fail at the first start has failed before the old home is retired.
- *Retired:* `retired.json`, on the old home. It passes every connection on to the new home.

The retired mark is written, synced and renamed into place only when the new control plane has said it
is ready. Before the mark, every failure, cut or restart ends with the old home running and nothing
lost. After it, the old home never runs again, and the mover goes on letting the new one go until it
answers. A home can move back: the old copy, its mark included, is deleted before.

Hold is a lease in the control plane's memory that the mover renews. It is never stored: neither a lost
mover nor the copied database can leave a home that takes no work. The new home holds too, until the
old one has become an ordinary server, for ten minutes at most: its agent is started anew for that.
What was scheduled meanwhile runs afterwards, once.

Apps keep running on both servers through all of this, and so do their addresses. What stops with the
control plane is the dashboard, buckets, domains only members may open, and for a moment functions.

### 2. What moves, and how it is compared

- **Database:** dumped after the control plane stepped aside, straight to the new server (processors
  may differ), every table's rows counted on both sides. The trial copy tells beforehand how long it
  takes.
- **Buckets:** the storage's own files, not the objects: names, keys, permissions, dates and unfinished
  uploads stay as they are. Its data files are named by their content and never change, so they are
  copied while it runs; its records after it stopped. The storage is started on the new server and must
  know every bucket and key of the database, with as many objects and bytes. (Tried with Garage 2.6.0
  from arm64 to arm64 and to amd64.)
- **Uploads** are copied as files. Certificates are not copied: every server's edge gets its own.
- **Settings:** what belongs to a machine stays with it: its name and token in Servera, its images,
  ports, address and build cache. Every other line of the home's `.env` goes over byte for byte, also
  those nobody knows.

A server that still keeps an old home's copy takes no new one until that copy is deleted. The copy on
the old home stays until a person deletes it. The new home shows it.

### 3. Only one home is obeyed

The installation has a **term**, one higher with each move. Every home proves its term with a
signature made from the installation's secret key. Agents keep the highest term and its proof on disk,
leave a control plane that says a lower one before they do anything for it, and tell every control
plane what they have seen. One that hears a proven higher term stops for good. A control plane that
starts asks the other servers' doors (below) the same before it begins any work.

So a computer or server brought back from a snapshot does not become a second home. It is not asked at
the installation's public address: that may well lead to the old home itself.

`servera-server home take` makes a copy the home on purpose, with a term above every known one: after
a restore from a backup older than the move, or when the old home is lost in the moment between the
mark and the start. The disaster recovery guide names it, and so does a control plane that stopped.
Taken on the old home in the middle of a move, it ends that move: the mover looks at the mark before
every step after it, and brings the old home back up when the mark is gone.

The new server ends the move by itself when the old one cannot: two minutes after it was let go, or as
soon as someone takes the home there. The old server finishes its own side when it comes back, however
much later that is.

### 4. The old home keeps the door open

Names lead to the old server until their records change, and no record has to change at the moment of
the move.

The home listens on its mesh address (`servera-home-door`, a container on the host's network beside
the control plane). Servers of the installation reach it there; environments and build steps do not.
What comes this way is believed about the visitor's address, so limits and logs keep telling visitors
apart. After a move **every other server's edge** passes the dashboard and the buckets on to it, and every agent is
told this address, with the dashboard's as fallback: when the old server is switched off, no other
server is cut off with it.

A former home keeps such a door for as long as it is a server, leading to the home of today, so
servers that know only the old one find the new one also after a second move.

Servera changes the records it can: the free name through the names service, records at Cloudflare
where it holds the token. The others are listed, each with the server it leads to now. A name is
pointed only when the new home's edge answers for it; the free name also waits for a database that is
reached by it and still on the old server. So that the new home can get its certificates before that,
an old home's edge passes the certificate authority's HTTP checks on to it. The old server can be
removed when no name leads to it, and Servera says which still do. It is not removed while the
installation's own address leads through it.

A server that has not been heard from since the move is not counted as lost: it is reported, and its
services are not started a second time elsewhere.

### 5. A server joins a home nobody can reach

An installation on a computer has no address a server could dial. It dials the server instead, and
WireGuard already does that: the person gives the server's address, and the join command carries the
server's mesh key and its place in the mesh. The computer opens the connection from inside, through any
router, and the server's agent finds the home at its mesh address. Nothing else listens on the server,
and nothing passes through anyone else.

Such a server joins to become the home: once it is connected, the dashboard offers the move, and a
person starts it. Until the installation has a public address, only the computer's own edge has
routes to its apps, and the server's edge listens on the server alone: renting a server publishes
nothing.

For this, agents keep the last mesh they were given and set it up again when they start. That also
closes an old gap: a server that restarted while the control plane was away came back without its
connections to the others.

### 6. The addresses of an installation from a computer

They stay. The way in through Cloudflare remains on the computer, whose edge passes everything on,
until the server answers by itself: the certificate is obtained first (the names service allows the
challenge for a name that is held), then the record changes in one step, and the old way in closes
once the new one answers from outside. From then on the limits of the free door no longer apply. An
installation that was private is open to everyone at its free name from then on. The names service
keeps the term with the name and refuses a lower one, so an old copy cannot take the name back. An
own domain published through a tunnel keeps its tunnel, which moves to the new home.

The computer keeps answering at the address its apps know, 127.0.0.1, and passes that on too.

### 7. The old server is emptied by its list

Its page shows what still needs it: services, volumes, names that lead to it, Servera's own old
copy. **Move Services…** moves the services without data at once, then those with data one after
another. What could not move is named with the reason and runs on where it was. Removing the server
is offered when everything has moved and no name leads to it; the question names the backups that
are nowhere else. The old copy does not hold the removal up.

## Consequences

- The dashboard is away for about as long as its database takes to copy: under a minute for most
  installations, told beforehand from the trial copy. Buckets are away as long. Small installations on
  virtual machines were away for some 15 seconds.
- Both servers of a move must run the same version, and every other server that is online an agent
  that knows terms and the door. Both are checked. One that is offline then, with an older agent,
  follows by the dashboard's address only.
- Tried on virtual machines: moves both ways, power cuts and cut lines, cancelling, a move after an
  upgrade from rc.43, a private home that moved to a server with its free name and certificate,
  emptying a server, and Servera's own backups afterwards. A home published through Cloudflare has
  not been moved for real yet.
- A server that restarts between the mark and the start is waited for.
- Database addresses of the form `tcp.<domain>` stay with the server they lead to. While a database is
  left on the old server, Servera does not point that name away from it by itself.
- Servera backs itself up about two minutes after the first start of every new term.

## Alternatives considered

- **Over SSH, before joining** (ADR 0098): needs a key to the server and a second way to install.
- **A connection through Cloudflare for the server that joins:** needs publishing first, and an
  agent's long-lived connection inside the free door's limits.
- **Copying the objects through S3:** new keys, dates and checksums, and bucket settings lost.
- **Replicating the database or the storage:** both ends must stay up to accept writes, which a
  computer that sleeps cannot promise, for a pause that happens once in an installation's life.
- **Asking the installation's public address which home is valid:** after a move without a change of
  records it leads to the old home, which would hear its own answer.
- **Stopping the control plane's container for the copy:** a person, an update or a restart starts it
  again, and what it writes then is lost.
- **Changing the records at the moment of the move:** the old answers stay in caches, and most records
  are not ours to change.
