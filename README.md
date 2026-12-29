# go-service-sandbox-app

A B5 cross client adaptation task built around one Go microservice.
Desktop browsers, mobile browsers, a native app and a legacy v1
client all read the same 240 record catalog from `workspace/`, and
the shipped build breaks the shared contract in a different way for
each of them: offset cursors drift when records are inserted mid
paging, timestamps render in an operations timezone instead of UTC,
image negotiation always returns the largest rendition, weak network
retries store duplicate bookmarks, legacy field names and request
aliases are ignored, and errors come back as plain text with no
trace identifier. `instruction.md` is the full contract a repair
must satisfy.

## Offline container path

One command builds the pinned images, the next runs the whole audit
pipeline with no network, and teardown removes everything it made:

```
docker compose build
docker compose run --rm verify
docker compose down -v --remove-orphans
```

Every stage, including the final runtime and verify stages, uses
`golang:1.22-alpine`, so `sh` and the `go` toolchain stay on `PATH`
in the shipped image. The module depends on the Go standard
library only, and the verify service runs with
`network_mode: none`. The runtime image carries the static
workspace binary plus the whole package, is served by the `app`
service on port 8080 for manual exploration of the starting
point, and can run `sh audit/verify_all.sh` offline in the same
container:

```
docker compose up app
curl -s localhost:8080/healthz
curl -s -H "X-Client-Class: mobile" "localhost:8080/v1/entries"
```

## Local path without containers

With Go 1.22 installed, the same pipeline runs directly:

```
sh audit/verify_all.sh
```

That script checks the package structure, verifies
`audit/SHA256SUMS`, scans dependency manifests, then builds and
exercises four variants in a scratch directory: the shipped
workspace (must fail the verifier), the reference repair (must pass,
twice, with identical report hashes), a second independent
implementation (must pass) and three negative controls (each must
fail). It exits 0 only when that whole pattern holds. Set
`AUDIT_WRITE=1` to refresh the committed logs under `audit/` from a
local run, then regenerate the manifest before committing.

To try a single variant by hand:

```
sh verifier/run_verifier.sh workspace
cp -r workspace /tmp/entries-fixed
sh solution/solve.sh /tmp/entries-fixed
sh verifier/run_verifier.sh /tmp/entries-fixed
```

`solution/solve.sh` applies `solution/reference.patch` to a workspace
copy. `solution/alt_impl/apply_alt_impl.sh` applies the alternative
implementation the same way. Neither script touches the shipped
`workspace/` unless you point it there.

## Layout

`task.yaml` names every part of the package. `instruction.md` is the
task statement and contract. `workspace/` is the initial service
with its client fixtures. `verifier/` is the independent behavior
only checker, split into functional, regression and interaction
suites, writing a deterministic `contract_report.json`.
`compatibility_matrix.md` maps each client class to the defaults and
field shapes it receives. `solution/` holds the reference patch and
the alternative implementation. `audit/` holds the verification
pipeline, the executed logs, the license scan and the checksum
manifest. `LICENSE_AND_PROVENANCE.md` records origin and licensing.

## Acceptance mapping

AC1, a complete task package: `task.yaml`, `instruction.md`,
`workspace/`, `solution/` and `verifier/` are all present and the
structural step of `audit/verify_all.sh` fails if any part goes
missing. AC2, independent reproducible startup: pinned images,
standard library only, deterministic seed and virtual clock, two
reference runs produce identical `contract_report.json` hashes in
`audit/repro_hashes.txt`. AC3, independent verifier coverage: the
functional, regression and interaction suites check pagination,
idempotency, UTC timestamps, image negotiation, legacy mapping,
error envelope, tracing, revalidation and p95 latency over HTTP
only. AC4, discrimination: the baseline and three negative controls
fail while the reference and alternative implementations pass, as
recorded in `audit/nop_result.txt`, `audit/negative_controls.txt`,
`audit/oracle_result.txt` and `audit/alt_impl_result.txt`. AC5,
provenance: `LICENSE` and `LICENSE_AND_PROVENANCE.md` with the scan
summary in `audit/compliance_scan.txt` and the seal in
`audit/SHA256SUMS`.
