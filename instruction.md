# Cross client adaptation for the entries service

One Go microservice in `workspace/` serves a 240 record field guide
catalog to desktop browsers, mobile browsers, a native app and a
legacy v1 client build. The routes exist and the catalog seeds
deterministically, but the cross client contract is broken in ways
each client class feels differently. Repair the service in place so
every rule below holds at the same time. Do not fork the logic per
client and do not change the seeded catalog, the route paths or the
record identifiers.

Run it with `go run .` inside `workspace/` (HOST and PORT come from
the environment, PORT=0 binds an ephemeral port and the first stdout
line reports `listening <addr>`), or build the containers described
in the README. The client fixtures in `workspace/fixtures/clients.json`
describe the classes the verifier simulates. This is version 3.0.0
of the package.

## Runtime, storage and cache

The service is a Go 1.23 module with two pinned third party drivers
declared in `workspace/go.mod` and locked in `workspace/go.sum`: the
pgx Postgres driver (`github.com/jackc/pgx/v5`) and the go-redis
client (`github.com/redis/go-redis/v9`). When `DATABASE_URL` is set,
records and bookmarks live in Postgres: the service migrates its
schema, seeds the 240 record catalog when the table is empty, and
serves every route from that store. When `REDIS_URL` is set, rendered
detail payloads, activity counters and a mirror of bookmark keys
live in Redis. With neither variable set, the same routes serve the
seeded in memory catalog, which is the shape local runs and the
behavior verifier use. `RESET_ON_START=1` truncates the tables and
flushes the service cache keys before seeding, so a verification run
replays from a known state.

`docker-compose.yml` runs five services on one internal network:
`db` (postgres:16.4-alpine, schema in `db/init/`), `cache`
(redis:7.2.4-alpine), `api` and `solve` (the workspace service wired
to both), and `verify` (which judges the mounted workspace exactly
as staged against the real database and cache containers, exiting
nonzero on the shipped baseline and 0 on a correct repair).
`GET /readyz` reports which store and cache backends are wired and
whether they answer; `GET /metrics` exposes request counters and
latency buckets; `GET /v1/regions` aggregates the catalog by region.
The repair must keep the Postgres and Redis paths working, not only
the in memory path: the same contract below holds on every backend.

## Catalog and ordering

`GET /healthz` returns `{"status":"ok","entries":<count>}`.

`GET /v1/entries` lists records in canonical order: `updated_at`
descending, `id` ascending as tie breaker. The seeded set runs from
`e-0001` (newest) to `e-0240` (oldest) against a fixed virtual clock
of 2026-11-02T09:00:00Z, so cold starts serve identical payloads.
The list response is `{"items":[...],"next_cursor":<string or
null>,"page_size":<items returned>,"total_hint":<catalog size>}`.

`POST /v1/entries` with `{"title": "...", "region": "..."}` creates
a record (201, v2 shape, next sequential id, timestamped just after
the virtual clock so it sorts first). A missing or blank title is a
400 validation error.

## Pagination that survives inserts

Paging uses an opaque `cursor` query parameter. Following
`next_cursor` to the end must return every record that existed when
paging started exactly once, with no skips and no duplicates, even
when a new record is inserted between page requests. A malformed or
tampered cursor is a 400 with code `invalid_cursor`, never a 500
and never a silent restart from page one.

## Client classes and defaults

Clients send `X-Client-Class: desktop`, `mobile` or `native`.
Defaults when the request does not say otherwise: desktop pages 20
records and asks for 1280 wide images, mobile pages 10 and asks for
480, native pages 20 and asks for 800. An unknown or missing class
falls back to the mobile safe defaults and still succeeds. An
explicit `limit` overrides the page size and is clamped to at most
50; a non numeric limit or a limit below 1 is a 400 with code
`invalid_limit`.

## Image negotiation

Every record has renditions at widths 320, 480, 640, 960, 1280 and
1600, addressed as `/img/<id>/<width>.jpg`. The `img_w` query
parameter (or the class default above) is a requested width: return
the smallest rendition that is at least the requested width, or the
largest rendition when the request exceeds the ladder. A non numeric
`img_w` or a value below 1 is a 400 with code
`invalid_image_width`. The v2 image object is
`{"url": "...", "width": <negotiated width>}`.

## Timestamps

Every timestamp the API emits, `updated_at` and bookmark
`created_at`, is UTC in RFC 3339 form with a `Z` suffix and second
precision, for example `2026-11-02T08:23:00Z`. No local offsets, no
fractional seconds, no space separated formats, on any client class.

## Legacy v1 compatibility

Clients sending `X-Client-Version` starting with `1.` receive the
legacy record shape: `id`, `name` (the title), `region`, `summary`,
`ts` (updated time as epoch seconds), `img` (the negotiated image
URL as a plain string) and `tags`. The v2 fields `title`,
`updated_at` and `image` must not appear in a legacy record. Legacy
request aliases keep working: `page_size` means `limit` and `img`
means `img_w`. Current clients keep receiving the v2 shape with
`title`, `updated_at` and the `image` object.

## Idempotent bookmark writes

`POST /v1/entries/{id}/bookmarks` with body
`{"user_ref": "...", "note": "..."}` saves a bookmark. Weak network
clients retry, so the write is keyed by the `Idempotency-Key`
header, which is required: a missing key is a 400 with code
`missing_idempotency_key`. The first request stores the bookmark and
returns 201 with `replayed:false`. A retry with the same key and the
same body returns 200, the same `bookmark_id`, `replayed:true` and
an `Idempotency-Replayed: true` response header, and stores nothing
new, including when retries arrive concurrently. The same key with a
different body or a different entry is a 409 with code
`idempotency_conflict`. A missing `user_ref` is a 400 with code
`validation_failed`; an unknown entry is a 404. The bookmark body is
`{"bookmark_id","entry_id","user_ref","note","created_at",
"replayed"}`. `GET /v1/entries/{id}/bookmarks` returns
`{"items":[...],"count":<n>}`.

## Errors, tracing and revalidation

Every error response is JSON of the form
`{"error":{"code":"...","message":"...","trace_id":"..."}}` with a
matching `X-Trace-Id` response header. When the client sends
`X-Trace-Id`, the service echoes that exact value in the header and,
on errors, in the envelope; otherwise it generates one. Successful
responses carry `X-Trace-Id` too. Unknown entries and unknown routes
are 404 with code `not_found`; a wrong method on a known route is
405 with code `method_not_allowed`. All JSON responses use
`Content-Type: application/json`.

`GET /v1/entries/{id}` returns an `ETag` header. A repeat request
with `If-None-Match` carrying that value returns 304 with an empty
body. The tag must change when the rendered representation changes,
so a legacy and a current rendering of the same record do not share
a tag.

## Performance

Mixed desktop, mobile and native list traffic against the seeded
catalog answers with p95 latency under 150 ms on loopback.

## What the verifier checks

`verifier/run_verifier.sh` builds the workspace, starts it on an
ephemeral loopback port and exercises only HTTP behavior: functional
contract checks, regression checks and per client interaction flows,
writing a deterministic `contract_report.json`. It exits 0 only when
every check passes. The shipped workspace fails it; a correct repair
passes it, and so does any other implementation that honors this
contract, whatever its internals. `sh audit/verify_all.sh` runs the
whole pipeline: structure, checksum manifest, compliance and SPDX
scan, the baseline, reference, alternative and negative control
variants in scratch copies. Under `docker compose run --rm verify`,
the `go test` suite in `verifier/` instead judges the mounted
workspace as staged against the live Postgres and Redis
containers, so the baseline fails and a repaired workspace
passes.
