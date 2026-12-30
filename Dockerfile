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
# tree is copied in; verifier, solution, audit and checkpoint
# material never enter the build or runtime images.
FROM golang:1.23.4-alpine3.21 AS build
ENV CGO_ENABLED=0 GOFLAGS=-mod=mod GOPROXY=off GOTOOLCHAIN=local \
    GOCACHE=/tmp/gocache GOPATH=/tmp/gopath GOMODCACHE=/opt/gomodcache HOME=/tmp
WORKDIR /src
COPY --from=deps /opt/gomodcache /opt/gomodcache
COPY workspace ./workspace
RUN mkdir -p /out && cd workspace && \
    go build -buildvcs=false -trimpath -ldflags "-s -w" -o /out/entriesd .

# Runtime stage serves the workspace service against the real
# Postgres and Redis containers when DATABASE_URL and REDIS_URL are
# set, and against the seeded in memory catalog when they are not.
# It carries the workspace source plus the module cache so the same
# image can rebuild the service in a clean room.
FROM golang:1.23.4-alpine3.21 AS runtime
ENV CGO_ENABLED=0 GOFLAGS=-mod=mod GOPROXY=off GOTOOLCHAIN=local \
    GOCACHE=/tmp/gocache GOPATH=/tmp/gopath GOMODCACHE=/opt/gomodcache \
    HOME=/tmp HOST=0.0.0.0 PORT=8080
WORKDIR /workspace
COPY --from=deps /opt/gomodcache /opt/gomodcache
COPY workspace ./workspace
COPY --from=build /out/entriesd /entriesd
EXPOSE 8080
CMD ["/entriesd"]

# Verify stage adds Python for the audit pipeline on top of the Go
# toolchain and the prefilled module cache. The package itself is
# mounted by docker-compose at run time, so this image stays free
# of verifier, solution, audit and checkpoint files as well.
FROM golang:1.23.4-alpine3.21 AS verify
RUN apk add --no-cache python3
ENV CGO_ENABLED=0 GOFLAGS=-mod=mod GOPROXY=off GOTOOLCHAIN=local \
    GOCACHE=/tmp/gocache GOPATH=/tmp/gopath GOMODCACHE=/opt/gomodcache \
    HOME=/tmp PYTHONDONTWRITEBYTECODE=1
WORKDIR /workspace
COPY --from=deps /opt/gomodcache /opt/gomodcache
CMD ["sh", "audit/verify_all.sh"]
