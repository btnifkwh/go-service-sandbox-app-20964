# Acceptance report

Executed locally through `sh audit/verify_all.sh` (POSIX sh plus
the Go toolchain only; both modules declare go 1.22 and every
container stage pins golang:1.22-alpine with sh and go on PATH).
The pipeline builds the verifier once, then exercises each variant
in a scratch directory over HTTP on an ephemeral loopback port. The
logs named below are the real output of that run.

## Results by variant

| Variant | Verifier result | Evidence |
| --- | --- | --- |
| Shipped workspace (nop) | 8 passed, 28 failed, exit 1 | audit/nop_result.txt |
| Reference repair | 36 passed, 0 failed, exit 0 | audit/oracle_result.txt |
| Reference repair, second run | 36 passed, 0 failed, identical report hash | audit/repro_hashes.txt |
| Alternative implementation | 36 passed, 0 failed, exit 0 | audit/alt_impl_result.txt |
| Control: hardcoded first page | 31 passed, 5 failed, exit 1 | audit/negative_controls.txt |
| Control: idempotency shortcut | 31 passed, 5 failed, exit 1 | audit/negative_controls.txt |
| Control: legacy generation dropped | 34 passed, 2 failed, exit 1 | audit/negative_controls.txt |

The deterministic reference report is `audit/contract_report.json`,
sha256 c7026d9de4f44064074ff7b9706321645ea8ba601269cb08038b0780714b57ff
on both runs. Measured p95 latency over 120 mixed client list
requests was under 1 ms for every variant, against a 150 ms budget;
the exact measured values are in each variant log.

## Acceptance criteria

AC1, complete task package: task.yaml, instruction.md, the initial
workspace with client fixtures, the reference solution, the
alternative implementation and the verifier are all present, and
the structure step of audit/verify_all.sh fails if any part is
removed.

AC2, independent reproducible startup: pinned golang:1.22-alpine
images for the build, runtime and verify stages, standard library only, deterministic 240 record seed and
virtual clock, network_mode none on the verify service, and two
reference runs producing identical contract_report.json hashes.

AC3, independent verifier coverage: 36 behavior only checks in
functional, regression and interaction suites covering cursor
pagination with insert stability, idempotent retries including 12
concurrent same key writes, UTC timestamps, image negotiation,
legacy v1 fields and aliases, error envelope and trace echo, ETag
revalidation, per client journeys and p95 latency.

AC4, discrimination: the baseline fails 28 checks, the three
negative controls fail 5, 5 and 2 checks, and two structurally
different correct implementations pass all 36.

AC5, provenance: LICENSE and LICENSE_AND_PROVENANCE.md grant MIT
including AI training and evaluation use, audit/compliance_scan.txt
and audit/spdx_inventory.txt record zero third party and zero
copyleft dependencies, and audit/SHA256SUMS seals the package.

## Container note

The Dockerfile builds the static workspace binary, and both the
runtime stage and the final verify stage use golang:1.22-alpine
and carry the whole package, so sh audit/verify_all.sh runs in
either image with sh and go on PATH and no network. Both modules are
standard library only and every build step sets GOPROXY=off, so the
build needs no network after the pinned base image pull.
