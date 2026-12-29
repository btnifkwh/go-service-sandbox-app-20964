# Pinned toolchain. The module uses the Go standard library only, so
# after the base image pull every build step runs offline: no module
# downloads, no package index, no network at verify time.
FROM golang:1.23.4-bookworm AS build
ENV CGO_ENABLED=0 GOFLAGS=-mod=mod GOPROXY=off GOTOOLCHAIN=local GOCACHE=/tmp/gocache
WORKDIR /src
COPY workspace ./workspace
RUN cd workspace && go build -trimpath -ldflags "-s -w" -o /out/entriesd .

# Runtime image is the static binary on an empty base. It serves the
# initial workspace exactly as shipped, which is the starting point
# of the task; the repaired variants are exercised by the verify
# image below.
FROM scratch AS runtime
COPY --from=build /out/entriesd /entriesd
ENV HOST=0.0.0.0 PORT=8080
EXPOSE 8080
USER 65534:65534
ENTRYPOINT ["/entriesd"]

# Verify image carries the whole package and runs the audit pipeline:
# baseline must fail, reference and alternative must pass, negative
# controls must fail, checksums and license scan must hold.
FROM golang:1.23.4-bookworm AS verify
ENV CGO_ENABLED=0 GOFLAGS=-mod=mod GOPROXY=off GOTOOLCHAIN=local GOCACHE=/tmp/gocache
WORKDIR /repo
COPY . .
CMD ["bash", "audit/verify_all.sh"]
