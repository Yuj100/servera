# 0127. A private address for buckets

- **Status:** Accepted
- **Date:** 2026-12-24
- **Refines:** [0017 Object storage](0017-object-storage.md)
- **Relates to:** [0028 Every service has one stable private address](0028-stable-service-addresses.md),
  [0113 Publishing a private installation](0113-publishing-a-private-installation.md),
  [0115 Moving the home](0115-moving-the-home.md)

## Context

A service reaches its bucket at `https://s3.<apps domain>`, the address that visitors use too. Its requests
leave the private network, need the public name, its DNS record and its certificate, and pass through
Cloudflare where the domain does. When the installation's names change, the service has to be deployed again.
Databases have had a private address from the start.

## Decision

1. **One name for all buckets, on the edge:** `s3.storage.servera.internal`. The edge is a member of every
   environment's network already and gets the name there (`EdgeAliases`), as it gets a private
   installation's storage host. The bucket is in the path, and the key decides what a request may do, as at
   the public address. A service's name has no dots, so none can take this one, and no service may have it,
   or a wildcard over it, as a domain: where the edge serves plain HTTP, that would get every app's requests.
2. **`PRIVATE_ENDPOINT` is `http://s3.storage.servera.internal`**, the same in every installation. `ENDPOINT`
   stays the public address: many apps sign the links that visitors open with it, and a signature covers the
   host. For that reason templates and Compose files keep `ENDPOINT`.
3. **Only from inside.** The route is matched by where a request comes from, too: the environments' networks,
   without the server's own address in them. A request from outside that sends the name as its `Host` gets
   what any unknown name gets, and so does the check of a domain (ADR 0101).
4. **On another server** the request goes to that server's edge, and over the mesh to the home's door
   (ADR 0115), always and not only after the home has moved. The mesh encrypts it. The door takes the name
   for the storage's.
5. **Not on a server whose agent is older.** An agent says that its edge serves the name
   (`FeatureStorageName`); one that does not is not sent it. A deployment that was given the name fails on
   such a server before anything is built and says what to update, and replicas are not placed there. The
   variable itself is always there: without it, a reference would become an empty value, and the app would
   start with that.
6. **A change of names does not touch it.** A service that refers to `PRIVATE_ENDPOINT` alone is not deployed
   again when an installation is published or moves to another domain.

## What connected apps go through

- **Once, at the update,** the edge leaves each environment's network and joins it again, because Docker keeps
  the names a container joined with. Requests that are under way between the edge and that environment's
  services can break, for about as long as the two calls take. It keeps its address, for apps that hold on to
  the one they looked up. Later buckets, new or renamed, change nothing at the edge.
- **When an installation is published or made private again,** the same happens once more: the public
  storage host is among the edge's names only while the installation is private (ADR 0113).
- **When the edge restarts or is replaced,** requests to the buckets fail until it is back, as they do at the
  public address. S3 clients try again.
- Databases and the services' own private addresses are not touched.

## Alternatives considered

- **An address holder for each bucket (ADR 0028).** It keeps an address while the container behind it comes and
  goes. A bucket has none, and each would cost one more container on every server that runs the environment.
- **`s3.servera.internal`:** taken by a service called `s3`.
- **`ENDPOINT` leads inside by itself:** the presigned links of every app would stop to open.
- **Leave the variable out while a server's agent is older:** it would come and go with the servers that are
  connected, and a deployment in between would get an empty endpoint.

## Consequences

- An app that both stores files and hands out presigned links needs a setting for each of the two addresses,
  or stays with `ENDPOINT`.
- Requests inside a server are plain HTTP on the environment's own network, as those to its services are.
- The buckets still depend on the home: they are on its disk (ADR 0017).
