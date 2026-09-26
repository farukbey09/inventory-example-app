# syntax=docker/dockerfile:1

# Keep in step with the `go` directive in go.mod: GOTOOLCHAIN=local inside the
# image means an older builder cannot fetch a newer toolchain to rescue itself.
FROM golang:1.26-alpine AS build

WORKDIR /src

# Manifests first, so the dependency layer stays cached across code edits.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 GOOS=linux go build \
    -trimpath \
    -ldflags="-s -w" \
    -o /out/auth-service \
    ./cmd/server

FROM gcr.io/distroless/static:nonroot

WORKDIR /
COPY --from=build /out/auth-service /auth-service

USER nonroot:nonroot

EXPOSE 8080

ENTRYPOINT ["/auth-service"]
