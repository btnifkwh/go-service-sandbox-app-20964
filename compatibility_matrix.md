# Client compatibility matrix

One catalog, one ordering, four renderings. The matrix below is the
contract `instruction.md` states in prose and the verifier checks
over HTTP. Defaults apply only when the request does not override
them; explicit `limit` and `img_w` always win, subject to the page
size clamp of 50 and the image ladder of 320, 480, 640, 960, 1280
and 1600.

| Client | Signal | Default page | Image request | Negotiated default | Record fields |
| --- | --- | --- | --- | --- | --- |
| Desktop browser | `X-Client-Class: desktop` | 20 | 1280 | 1280 | v2: title, updated_at, image object |
| Mobile browser | `X-Client-Class: mobile` | 10 | 480 | 480 | v2: title, updated_at, image object |
| Native app | `X-Client-Class: native` | 20 | 800 | 960 | v2: title, updated_at, image object |
| Unknown or missing | anything else, or no header | 10 | 480 | 480 | v2, mobile safe defaults |
| Legacy v1 build | `X-Client-Version: 1.x` | class default | class default | per ladder | v1: name, ts epoch, img string |

Shared across every row: canonical order (updated_at descending, id
ascending), opaque sort key cursors that survive inserts, UTC RFC
3339 timestamps in v2 records, idempotent bookmark writes keyed by
`Idempotency-Key`, the uniform error envelope with `X-Trace-Id`
echo, and ETag revalidation where the tag differs between the v1
and v2 renderings of the same record.

Legacy request aliases: `page_size` is read as `limit` and `img` is
read as `img_w` when the client version starts with `1.`. Current
clients sending the alias names get the class defaults, which keeps
the alias surface exactly as wide as the legacy build needs.

Failure shapes are identical for every client: 400
`invalid_cursor`, `invalid_limit`, `invalid_image_width`,
`missing_idempotency_key` and `validation_failed`, 404 `not_found`,
405 `method_not_allowed`, 409 `idempotency_conflict`, each in the
`{"error":{"code","message","trace_id"}}` envelope.
