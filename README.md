# go-service-sandbox-app

Version 3.0.0. A B5 cross client adaptation task built around one
Go microservice. Desktop browsers, mobile browsers, a native app
and a legacy v1 client all read the same 240 record catalog from
`workspace/`, and the shipped build breaks the shared contract in a
different way for each of them: paging positions drift when records
are inserted mid sweep, timestamps render in an operations timezone
instead of UTC, image negotiation returns the largest rendition,
weak network retries store duplicate bookmarks, legacy field names
and request aliases are ignored, and errors come back as plain text
with no trace identifier. `instruction.md` is the full contract a
repair must satisfy.

## Container path

One command builds the pinned images, the next judges the mounted
workspace exactly as staged against real Postgres and Redis
containers on an internal network, and teardown removes everything
it made. The shipped baseline exits nonzero; a workspace carrying
a correct repair exits 0:

```
docker compose build
docker compose run --rm verify
docker compose down -v --remove-orphans
```

Services: `db` is postgres:16.4-alpine with the schema in
`db/init/`, `cache` is redis:7.2.4-alpine, `api` and `solve` run the
workspace service wired to both through `DATABASE_URL` and
`REDIS_URL`, and `verify` runs `go test -count=1 -v .` in the
`verifier/` module
with the package mounted and `REQUIRE_LIVE_INFRA=1`, so whichever
workspace state is staged is exercised cross container against the
live database and cache. The whole package audit, proving the
baseline, reference, alternative and negative control variants in
scratch copies, is `sh audit/verify_all.sh` in the local path
below. Every Go stage pins
golang:1.23.4-alpine3.21. The dependency stage downloads the exact
modules in `workspace/go.mod` and `workspace/go.sum`, the pgx
Postgres driver and the go-redis client, into a module cache that
later stages reuse with the proxy disabled. The build and runtime
images carry only the workspace tree, never the verifier, solution,
audit or checkpoint material.

## Local path without containers

With Go 1.23 and Python 3 installed, the same pipeline runs
directly against the in memory backend:

```
sh audit/verify_all.sh
```

That script checks the package structure, verifies
`audit/SHA256SUMS`, runs the compliance and SPDX scan, then builds
and exercises variants in a scratch directory: the shipped
workspace (must fail the verifier), the reference repair (must pass
twice with identical report hashes), a second independent
implementation (must pass) and three negative controls (each must
fail). It exits 0 only when that whole pattern holds. Set
`AUDIT_WRITE=1` to refresh the committed logs under `audit/` from a
local run, then regenerate the manifest with
`python3 -B audit/make_manifest.py` before committing.

To try a single variant by hand:

```
sh verifier/run_verifier.sh workspace
cp -r workspace /tmp/entries-fixed
sh solution/solve.sh /tmp/entries-fixed
sh verifier/run_verifier.sh /tmp/entries-fixed
```

`solution/solve.sh` applies `solution/reference.patch` to a
workspace copy by default, and `ALT=1 sh solution/solve.sh`
applies `solution/alt_impl.patch`, the alternative implementation,
the same way. Application is idempotent and converts between the two
repairs. Neither script touches the shipped `workspace/` unless
you point it there.

## Layout

`task.yaml` names every part of the package. `instruction.md` is
the task statement and contract. `workspace/` is the initial
service: twenty one Go modules covering configuration, the seeded
catalog, client profiles, pagination, rendering, image negotiation,
validation, middleware, metrics, health, the in memory store, the
Postgres store, the Redis cache and the idempotency ledger, plus
client fixtures. `verifier/` is the independent behavior only
checker, split into functional, regression and interaction suites,
writing a deterministic `contract_report.json`.
`compatibility_matrix.md` maps each client class to the defaults
and field shapes it receives. `solution/` holds the reference
patch, the alternative patch and the patch applier. `audit/` holds
the verification pipeline, the executed logs, the compliance scan,
the SPDX inventory and the checksum manifest. `milestones/` and
`checkpoints/` hold the four milestone checkpoints.
`LICENSE_AND_PROVENANCE.md` records origin and licensing.

## Acceptance mapping

AC1, a complete task package: `task.yaml`, `instruction.md`,
`workspace/`, `solution/` and `verifier/` are all present and the
structural step of `audit/verify_all.sh` fails if any part goes
missing. AC2, independent reproducible startup: pinned images and
pinned Go modules, deterministic seed and virtual clock, two
reference runs produce identical `contract_report.json` hashes in
`audit/repro_hashes.txt`, and the compose stack rebuilds from empty
volumes on an internal network. AC3, independent verifier coverage:
the functional, regression and interaction suites check pagination,
idempotency, UTC timestamps, image negotiation, legacy mapping,
error envelope, tracing, revalidation and p95 latency over HTTP
only, and the live run repeats them against Postgres and Redis.
AC4, discrimination: the baseline and three negative controls fail
while the reference and alternative implementations pass, as
recorded in `audit/nop_result.txt`, `audit/negative_controls.txt`,
`audit/oracle_result.txt` and `audit/alt_impl_result.txt`. AC5,
provenance: `LICENSE` and `LICENSE_AND_PROVENANCE.md` with the scan
summary in `audit/compliance_scan.txt`, the module inventory in
`spdx_inventory.json` and the seal in `audit/SHA256SUMS`.
