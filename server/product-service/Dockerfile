# syntax=docker/dockerfile:1

# Keep in step with the `go` directive in go.mod: GOTOOLCHAIN=local inside the
# image means an older builder cannot fetch a newer toolchain to rescue itself.
FROM golang:1.26-alpine AS build

WORKDIR /src

# Manifests first, so the dependency layer stays cached across code edits.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# CGO_ENABLED=0 gives a static binary, which is what allows a libc-free runtime.
# -trimpath keeps local paths out of the binary; -s -w drop the symbol table.
RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags="-s -w" \
    -o /out/product-service \
    ./cmd/server

# distroless/static holds CA certificates, /etc/passwd and tzdata — no shell, no
# package manager. The :nonroot tag ships uid 65532.
FROM gcr.io/distroless/static:nonroot

WORKDIR /
COPY --from=build /out/product-service /product-service

USER nonroot:nonroot

EXPOSE 8080

# No HEALTHCHECK: there is no shell to run one with, and Kubernetes probes are
# what matter in the Deployment.
ENTRYPOINT ["/product-service"]
