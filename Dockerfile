# Pinned toolchain. The module uses the Go standard library only, so
# after the base image pull every build step runs offline: no module
# downloads, no package index, no network at verify time.
# Every stage, including the final runtime and verify stages, uses
# golang:1.22-alpine so sh and the go toolchain stay on PATH in the
# shipped image and sh audit/verify_all.sh runs inside it offline.
FROM golang:1.22-alpine AS build
ENV CGO_ENABLED=0 GOFLAGS=-mod=mod GOPROXY=off GOTOOLCHAIN=local GOCACHE=/tmp/gocache GOPATH=/tmp/gopath HOME=/tmp
WORKDIR /src
COPY workspace ./workspace
RUN mkdir -p /out && cd workspace && go build -buildvcs=false -trimpath -ldflags "-s -w" -o /out/entriesd .

# Runtime stage: the static workspace binary plus the whole package
# on golang:1.22-alpine. It serves the initial workspace exactly as
# shipped by default, and because sh, go and the audit tree are all
# present, sh audit/verify_all.sh also runs in this same image with
# no network. CMD (not ENTRYPOINT) keeps that override working.
FROM golang:1.22-alpine AS runtime
ENV CGO_ENABLED=0 GOFLAGS=-mod=mod GOPROXY=off GOTOOLCHAIN=local GOCACHE=/tmp/gocache GOPATH=/tmp/gopath HOME=/tmp HOST=0.0.0.0 PORT=8080
WORKDIR /repo
COPY . .
COPY --from=build /out/entriesd /entriesd
EXPOSE 8080
CMD ["/entriesd"]

# Final verify stage, also golang:1.22-alpine with sh and go on PATH.
# It carries the whole package and runs the audit pipeline: baseline
# must fail, reference and alternative must pass, negative controls
# must fail, checksums and license scan must hold. The pipeline is
# POSIX sh plus the Go toolchain only.
FROM golang:1.22-alpine AS verify
ENV CGO_ENABLED=0 GOFLAGS=-mod=mod GOPROXY=off GOTOOLCHAIN=local GOCACHE=/tmp/gocache GOPATH=/tmp/gopath HOME=/tmp
WORKDIR /repo
COPY . .
CMD ["sh", "audit/verify_all.sh"]
