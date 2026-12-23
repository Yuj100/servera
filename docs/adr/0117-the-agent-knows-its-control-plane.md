# 0117. The agent knows its control plane

- **Status:** Accepted
- **Date:** 2026-12-23
- **Refines:** [0009 Networking](0009-networking.md), [0022 One-click upgrades](0022-one-click-upgrades.md), [0072 Internal security review](0072-internal-security-review.md), [0095 Moving the installation's domains](0095-moving-the-installations-domains.md)

## Context

The agent has the Docker socket, so whoever it obeys has the server. It found its control plane by a
name, `servera-server`, and obeyed what answered there: it showed its token, and nothing was asked in
return. The agent and the edge are also in every environment's network, for health checks and routing,
and Docker's DNS answers a name from any network a container is in. A service's name is a name in such
a network, and none was refused.

Any one of these alone would be harmless. Together they let the name of a service decide whom the
agent obeys. An upgrade could then name any image, which runs with the Docker socket.

## Decision

Four layers. The first two keep a service from being taken for the control plane, each without the
other; the third keeps anyone else from it. The fourth limits what an answerer that got through could
do, and is no substitute for the others: a control plane runs containers and reads volumes, that is its
work.

### 1. Servera's names are Servera's

A service cannot be called what one of Servera's containers is called, `localhost`, or what the planner
calls the containers it makes (`srv-…` with an id in it): the edge dials those in every environment.
`model.ReservedName` is the one list. A name that comes out as a reserved one gets `-app` behind it,
wherever services are named, since all of them use `model.Slugify`. `networking.aliases` refuses a new
one, and the Railway importer leaves it out and says so. The rest of the `servera-` and `srv-` names
stay free: people have services called that.

A service that has such a name from before keeps it, and its settings can be saved. The planner leaves
the bare name out of what it sends to the agents. The long forms (`servera-server.servera.internal`),
which are what variables use, stay: nothing of Servera's is looked up by them.

### 2. Docker says where Servera's containers are

- The agent asks the Docker API for the address of the container its control plane's URL names, on
  `servera-system`, at every dial, so a container made again is found again. With no such container
  running there, it waits.
- Any other name in a plain `ws://` URL may lead anywhere but into an environment's network.
- The edge dials `servera-server.servera-system` and `servera-agent.servera-system`. Docker resolves
  `<name>.<network>` in that network alone, and a service cannot have such a name: a name is one label,
  or ends in `.servera.internal` or `.railway.internal`. The agent writes this form itself, so neither
  the settings nor the control plane had to change.
- The agent's own endpoint for the edge asks Docker which addresses are the edge's.

### 3. The control plane proves itself first

Both sides know the hash of the node's token: the control plane stores it, the agent computes it. The
agent dials with a fresh X25519 key signed with that hash (HMAC-SHA256) and no token. The control plane
finds the node whose hash fits, and answers in the header of the WebSocket's answer with its own key,
signed over both. From the exchange and the hash come two keys (HKDF), and every message after it is
sealed with AES-256-GCM under its number. So:

- an agent hears nothing from, and tells nothing to, what does not know its node;
- something between the two that passes the handshake on can neither read nor add a message;
- the token goes to the control plane inside the sealed connection, where it is still required. The hash
  in the database alone does not make an agent, as before.

Files of builds and functions are fetched over HTTP. There the agent shows a token derived for downloads
only, which connects no agent. The files' checksums came over the sealed connection. That token is
derived from the hash, which is all the control plane has: whoever reads the hash in the database or in a
backup of it can download the uploads and functions deployed to that server, until it gets a new token.
They could read what is in the database already; the files are what this adds. A secret of its own for
downloads would have to be stored beside the hash and would be read with it.

**Neighbouring versions** ([ADR 0021](0021-upgrade-compatibility.md)). An agent up to v0.1.0-rc.45 sends
its token in the `Authorization` header and is served as before. A control plane up to rc.45 answers a
request without that header with 401; a newer one marks its own 401. On an unmarked one the agent
connects the old way if

- the address says who answers: `wss://` by its certificate, an address in the mesh by its WireGuard key,
  the name of one of Servera's own containers by Docker (layer 2), or
- no control plane has ever proven itself to it (`control-plane.json` in the agent's data directory
  remembers that one did, for this token), and it knows no address of the first kind.

Otherwise it refuses, and says which file to remove after going back to rc.45 by hand. A failed upgrade
does not come to this: on the control plane's server Docker says who answers, so its agent takes the
earlier control plane back also when the failed one had proven itself, and the other servers follow only
after an upgrade worked.

**A token shown in the clear proves nothing any more.** In the second case the token goes to whoever
answered, and who has the token has the hash. The agent writes that down before it sends it, and from
then on a proof with that token does not make a control plane certain (layer 4). A new token does. Nor
does such a control plane move the agent to another address: one it names itself, `wss://` or not, would
vouch for nobody but it.

### 4. What the control plane can ask for

**An upgrade is to Servera's images.**

The agent starts the upgrader only from `…/servera-agent@sha256:…`, with `…/servera-server@sha256:…`
for the control plane, from Servera's own registry, from the one its current image came from, or from
the one named in `SERVERA_UPGRADE_REGISTRY` in the server's `.env`. Changing to a mirror is therefore
decided on the server ([upgrading](../guides/upgrading.md#private-images)).

**Requests and the desired state name only what is a service's**: containers, volumes and networks by the
names the planner gives them, and builds by theirs. The agent refuses the rest before it does anything:
Servera's own containers and volumes, a container's id, a folder of the host, the host's network. The one
exception is the nightly backup of `servera-db`.

**What changes Servera itself needs a certain control plane**: an upgrade, a move of the home and a new
address of the dashboard are taken only from one whose address says who answers (`wss://`, the mesh,
Docker), or that proved itself with a token never shown in the clear. A move needs both servers on one
version anyway, and an upgrade starts with the control plane's server, so an installation in the middle
of one loses nothing by it.

### The upgrade that brings this

The agent and the edge of the release before still go by the bare names, and an upgrade stops the
control plane, for minutes when its database moves to a newer PostgreSQL. So `upgrade.sh`, which is
always the new release's, replaces this server's agent first when it or the edge still uses them, while
the control plane still runs, and waits up to a minute until the edge has the new addresses. Later
upgrades restart both together. It also names the services that have one of Servera's names, and the
guide says what to do about one that nobody knows.

The control plane of rc.45 sees that restart as a failure of the deploys at work on this server. The
script notes them before, and puts those it broke off back in the queue once the control plane is up. From
this release on the control plane does that itself, once for each deployment: a build that brings the
agent down would otherwise start over for ever.

## Alternatives considered

- **Reserve everything that begins with `servera-` or `srv-`:** simpler to say, and it takes the names of
  services that harm nothing.
- **Rename services that have a reserved name:** their variables and other services name them.
- **Keep the agent out of the environments' networks:** health checks, functions and waking depend on it.
- **TLS between the agent and the control plane on one server:** a certificate to make, keep and renew
  for a connection inside one machine, and nothing for a server that joined over plain HTTP. The token
  is a secret both already share.
- **A static key of the control plane, pinned at the first connection:** the first connection is as
  unproven as before, and the key has to move with the home (ADR 0115). The nodes' hashes move with the
  database already.
- **Only a proof, without sealing:** a program between the two passes the proof on and then speaks for
  itself.
- **Refuse control planes that cannot prove themselves at once:** a worker upgraded before the home would
  be cut off.
- **Verify the image's signature in the agent:** stronger than its registry, and worth doing; it needs
  the signature tooling and its trust roots in the agent, and mirrors that carry signatures.

## Consequences

- A service with one of these names is redeployed once, without downtime for an app and with a restart
  for one with a volume, and no longer answers to the bare name. Nothing else restarts.
- The edge's configuration is loaded once more, with the new addresses. Open streams stay.
- Until the first proof, an agent on a plain `ws://` URL to another machine can still be answered by
  something in the network between that says it is an old release. It gets the node's token and runs
  containers there with the services' volumes: that server has to be counted as taken over. Layer 4 keeps
  it from asking for the host outright, not from looking for another way there. On the control plane's
  own server layer 2 leaves nothing in between.
- Agents up to rc.45 sent their token with every connection. Who recorded it on the way to a server
  reached over plain `ws://` can still give the proof after the upgrade, and the agent cannot know: such
  a server needs a new token once, unless the network between is trusted.
- A server on a plain `ws://` URL that is upgraded before its control plane, or joined while that is still
  on rc.45, shows its token once more. It keeps working, but takes no upgrade from the dashboard, no move
  of the home and no new address of the dashboard until it has a new token.
- A server that joins gets the registry of the control plane's own image in its command (`--registry`), or
  an installation that runs from a mirror could not upgrade it.
- A public TCP port of a service with a reserved name leads to its long form, since nothing answers to the
  bare one.
- While `upgrade.sh` replaces an agent of rc.45, for a second or two, the edge still asks for
  `servera-agent` by its bare name about certificates and services that sleep.
- The container of the control plane's database has to be called `servera-db`, as every stack has it, or
  its nightly backup is refused.
- What is downloaded over plain HTTP between machines can still be read on the way, as before.
- The registry's name does not say how old an image is: a control plane can still ask for an earlier
  release of Servera.
- Once rc.45 is no longer supported as a neighbour, the old way can go, on both sides.
