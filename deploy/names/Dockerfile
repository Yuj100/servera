# The names service (ADR 0094): free names under servera.run for installations without a domain.
#   docker build -f deploy/names/Dockerfile -t servera-names .
# It needs DATABASE_URL and CLOUDFLARE_API_TOKEN (see cmd/servera-names).
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/servera-names ./cmd/servera-names
COPY internal/names ./internal/names
ARG TARGETOS=linux
ARG TARGETARCH
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w" -o /out/servera-names ./cmd/servera-names

FROM alpine:3.23
RUN apk add --no-cache ca-certificates && adduser -D -H -u 10001 names
COPY --from=build /out/servera-names /usr/local/bin/servera-names
USER names
EXPOSE 8080
ENTRYPOINT ["servera-names"]
