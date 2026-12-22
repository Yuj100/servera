# Servera's edge (ADR 0063): Caddy, as the official image ships it, built with the modules the edge
# needs beyond it: caddy-ratelimit, by Caddy's author, for rate limits per domain; caddy-dns/acmedns,
# from the caddy-dns organisation, for the free name's wildcard certificate through DNS challenges
# (ADR 0094); and Servera's own streamguard (ADR 0096, in ./streamguard), which keeps streams open
# across reloads and ends the ones whose route lost its access. The modules are pinned, and every
# dependency is verified against the Go checksum database when it is built.
#
# The image is versioned on its own (VERSION): <Caddy version>-<revision>. A Servera release
# publishes it only when VERSION changes, so an upgrade restarts the edge only when the edge itself
# changed. Any change to what comes out of it needs a new VERSION, here and in deploy/production's
# compose files.
#
#   docker build -t servera-edge images/edge
ARG CADDY_VERSION=2.11.9
# Compiled on the machine that builds, for the one that will run it: emulating the other processor took
# a quarter of an hour.
FROM --platform=$BUILDPLATFORM caddy:${CADDY_VERSION}-builder-alpine AS build
ARG RATELIMIT_VERSION=v0.1.1-0.20260612195517-5625512f24f6
ARG ACMEDNS_VERSION=v0.7.0
COPY streamguard /src/streamguard
# Go's HTTP server drops a request it has just read when it is shutting down, and Caddy shuts the old one
# down with every new configuration (ADR 0109). With this line it answers the request first. Only this
# compiler may build: another one, fetched on the way, would not have the change.
ENV GOTOOLCHAIN=local
RUN f="$(go env GOROOT)/src/net/http/server.go" && at='c.setState(c.rwc, StateActive, runHooks)' && \
      sed -i "/$at/,/return/ s/if c.server.shuttingDown() {/if c.server.shuttingDown() \&\& err != nil {/" "$f" && \
      [ "$(grep -c 'if c.server.shuttingDown() && err != nil {' "$f")" = 1 ]
ARG TARGETOS
ARG TARGETARCH
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH xcaddy build \
      --with github.com/mholt/caddy-ratelimit@${RATELIMIT_VERSION} \
      --with github.com/caddy-dns/acmedns@${ACMEDNS_VERSION} \
      --with github.com/servera-build/servera/images/edge/streamguard=/src/streamguard

FROM caddy:${CADDY_VERSION}-alpine
COPY --from=build /usr/bin/caddy /usr/bin/caddy
LABEL org.opencontainers.image.title="Servera edge" \
      org.opencontainers.image.description="Caddy with the rate limit, acme-dns and stream guard modules" \
      org.opencontainers.image.licenses="Apache-2.0" \
      dev.servera.edge.modules="rate_limit acmedns servera_stream_guard"
