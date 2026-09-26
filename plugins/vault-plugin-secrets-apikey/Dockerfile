# syntax=docker/dockerfile:1
#
# A Vault image with this plugin baked in.
#
# Copying the binary into a running pod would work once and then be lost on the
# next restart, because the container filesystem is not persisted. Baking it into
# the image is what makes the plugin part of the deployment artefact — the same
# reason application code ships in an image rather than being copied in.

FROM golang:1.26-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

# The plugin runs inside the Vault container, so it is built for that platform,
# not for the machine running docker build.
ARG TARGETOS=linux
ARG TARGETARCH=arm64

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build \
    -trimpath \
    -ldflags="-s -w" \
    -o /out/vault-plugin-secrets-apikey \
    .

FROM hashicorp/vault:2.0.4

# Vault refuses to load a plugin from a directory it can write to, and refuses a
# binary whose SHA256 does not match what was registered. Both checks exist so a
# compromised Vault cannot quietly swap a plugin for another.
COPY --from=build --chown=root:root --chmod=0555 \
    /out/vault-plugin-secrets-apikey /vault/plugins/vault-plugin-secrets-apikey
