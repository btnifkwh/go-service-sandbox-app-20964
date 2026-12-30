-- Initial schema for the entries catalog. The service migration
-- creates the same objects when they are absent, so a database
-- volume created without this directory still converges; running
-- both is idempotent.
CREATE TABLE IF NOT EXISTS entries (
    seq integer PRIMARY KEY,
    id text NOT NULL UNIQUE,
    title text NOT NULL,
    region text NOT NULL,
    summary text NOT NULL,
    updated_at timestamptz NOT NULL,
    tags text[] NOT NULL DEFAULT '{}'
);

CREATE INDEX IF NOT EXISTS entries_canonical_idx
    ON entries (updated_at DESC, id ASC);

CREATE TABLE IF NOT EXISTS bookmarks (
    seq integer PRIMARY KEY,
    id text NOT NULL UNIQUE,
    entry_id text NOT NULL REFERENCES entries(id),
    user_ref text NOT NULL,
    note text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL
);

CREATE INDEX IF NOT EXISTS bookmarks_entry_idx
    ON bookmarks (entry_id, id);

CREATE TABLE IF NOT EXISTS idempotency_keys (
    key text NOT NULL,
    entry_id text NOT NULL,
    fingerprint text NOT NULL,
    bookmark_id text NOT NULL,
    recorded_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idempotency_keys_key_idx
    ON idempotency_keys (key);

CREATE TABLE IF NOT EXISTS service_state (
    name text PRIMARY KEY,
    value bigint NOT NULL
);
