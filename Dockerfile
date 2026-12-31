# Pinned toolchain and pinned Go modules. The dependency stage
# downloads the exact modules named in workspace/go.mod and
# workspace/go.sum (the pgx Postgres driver and the go-redis
# client) into a module cache that every later stage reuses with
# the proxy disabled, so builds after that stage run offline.
FROM golang:1.23.4-alpine3.21 AS deps
ENV CGO_ENABLED=0 GOFLAGS=-mod=mod GOTOOLCHAIN=local \
    GOCACHE=/tmp/gocache GOPATH=/tmp/gopath GOMODCACHE=/opt/gomodcache HOME=/tmp
WORKDIR /src
COPY workspace/go.mod workspace/go.sum ./workspace/
RUN cd workspace && go mod download && go mod verify

# Build stage compiles the workspace service. Only the workspace
# tree is copied in, so the build and runtime images carry the
# service source and nothing else from the package.
FROM golang:1.23.4-alpine3.21 AS build
ENV CGO_ENABLED=0 GOFLAGS=-mod=mod GOPROXY=off GOTOOLCHAIN=local \
    GOCACHE=/opt/gocache GOPATH=/tmp/gopath GOMODCACHE=/opt/gomodcache HOME=/tmp
WORKDIR /src
COPY --from=deps /opt/gomodcache /opt/gomodcache
COPY workspace ./workspace
RUN mkdir -p /out && cd workspace && \
    go build -buildvcs=false -trimpath -ldflags "-s -w" -o /out/entriesd .

# Runtime stage serves the workspace service against the real
# Postgres and Redis containers when DATABASE_URL and REDIS_URL are
# set. It carries the Go toolchain and module cache; compose mounts
# the current workspace read only into the api service, whose entry
# command copies it to a scratch build directory and compiles the
# latest staged source before serving, so patch state always takes
# effect in the live api.
FROM golang:1.23.4-alpine3.21 AS runtime
ENV CGO_ENABLED=0 GOFLAGS=-mod=mod GOPROXY=off GOTOOLCHAIN=local \
    GOCACHE=/opt/gocache GOPATH=/tmp/gopath GOMODCACHE=/opt/gomodcache \
    HOME=/tmp HOST=0.0.0.0 PORT=8080
WORKDIR /workspace
COPY --from=deps /opt/gomodcache /opt/gomodcache
COPY --from=build /opt/gocache /opt/gocache
COPY workspace ./workspace
COPY --from=build /out/entriesd /entriesd
EXPOSE 8080
CMD ["/entriesd"]

# Verify stage adds Python on top of the Go toolchain and the
# prefilled module cache. The package itself is mounted by
# docker-compose at run time, so this image also carries only the
# toolchain, the module cache and the mounted tree.
FROM golang:1.23.4-alpine3.21 AS verify
RUN apk add --no-cache python3
ENV CGO_ENABLED=0 GOFLAGS=-mod=mod GOPROXY=off GOTOOLCHAIN=local \
    GOCACHE=/opt/gocache GOPATH=/tmp/gopath GOMODCACHE=/opt/gomodcache \
    HOME=/tmp PYTHONDONTWRITEBYTECODE=1
WORKDIR /workspace
COPY --from=deps /opt/gomodcache /opt/gomodcache
COPY --from=build /opt/gocache /opt/gocache
CMD ["python3", "--version"]
