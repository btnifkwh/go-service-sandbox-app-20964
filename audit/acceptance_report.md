# Acceptance report

Version 3.0.0, executed locally through `sh audit/verify_all.sh`
(POSIX sh wrapper, Python 3 pipeline, Go 1.23 toolchain; container
stages pin golang:1.23.4-alpine3.21, postgres:16.4-alpine and
redis:7.2.4-alpine). The pipeline builds the verifier once, then
exercises each variant in a scratch directory over HTTP on an
ephemeral loopback port. The logs named below are the real output
of that run. Under `docker compose run --rm verify` the verify
service instead runs `go test -count=1 -v .` in the verifier
module directly against the mounted workspace, with live probes
against the api service (which compiles the mounted workspace at
startup) and the real Postgres and Redis containers on the
internal compose network.

## Results by variant

| Variant | Verifier result | Evidence |
| --- | --- | --- |
| Shipped workspace (nop) | 9 passed, 27 failed, exit 1 | audit/nop_result.txt |
| Reference repair | 36 passed, 0 failed, exit 0 | audit/oracle_result.txt |
| Reference repair, second run | 36 passed, 0 failed, identical report hash | audit/repro_hashes.txt |
| Alternative implementation | 36 passed, 0 failed, exit 0 | audit/alt_impl_result.txt |
| Control: hardcoded first page | 33 passed, 3 failed, exit 1 | audit/negative_controls.txt |
| Control: idempotency shortcut | 31 passed, 5 failed, exit 1 | audit/negative_controls.txt |
| Control: legacy generation dropped | 34 passed, 2 failed, exit 1 | audit/negative_controls.txt |

The deterministic reference report is `audit/contract_report.json`,
sha256 c7026d9de4f44064074ff7b9706321645ea8ba601269cb08038b0780714b57ff
on both runs. Patch similarity between the reference and
alternative repairs measures 0.3870 by SequenceMatcher, under the
0.45 bound. Measured p95 latency over 120 mixed client list
requests was under 1 ms for every variant, against a 150 ms budget;
the exact measured values are in each variant log.

## Acceptance criteria

AC1, complete task package: task.yaml, instruction.md, the initial
workspace with client fixtures, the reference solution, the
alternative implementation and the verifier are all present, and
the structure step of audit/verify_all.sh fails if any part is
removed.

AC2, independent reproducible startup: pinned container images and
pinned Go modules (pgx Postgres driver, go-redis client, locked in
workspace/go.sum), deterministic 240 record seed and virtual clock,
five compose services on an internal network, and two reference
runs producing identical contract_report.json hashes.

AC3, independent verifier coverage: 36 behavior only checks in
functional, regression and interaction suites covering cursor
pagination with insert stability, idempotent retries including 12
concurrent same key writes, UTC timestamps, image negotiation,
legacy v1 fields and aliases, error envelope and trace echo, ETag
revalidation, per client journeys and p95 latency, repeated live
against Postgres and Redis in the compose verify run.

AC4, discrimination: the baseline fails 27 checks, the three
negative controls fail 3, 5 and 2 checks, and two structurally
different correct implementations pass all 36. Patch application is
idempotent, converts between the two repairs, and the pipeline
normalizes an already repaired staged workspace back to the
baseline before staging variants.

AC5, provenance: LICENSE and LICENSE_AND_PROVENANCE.md grant MIT
including AI training and evaluation use, audit/compliance_scan.txt
and audit/spdx_inventory.txt record every direct and transitive Go
module with its SPDX identifier and zero copyleft dependencies, and
audit/SHA256SUMS seals the package.

## Container note

The Dockerfile dependency stage downloads the locked modules into a
cache that build, runtime and verify stages reuse with the proxy
disabled. Build and runtime images carry only the workspace tree;
the verify image adds Python and receives the package as a compose
volume mount. The api service mounts the staged workspace read
only and compiles it at startup, so it always serves the current
patch state against the real database and cache; the verify
service depends on all three and runs the Go test suite plus live
readiness, cache hit and persistence probes cross container.
