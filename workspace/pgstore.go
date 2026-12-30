package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// pgStore is the Postgres backed entryStore. It owns its schema
// migration and seeding so a fresh database volume and a long lived
// one converge on the same catalog shape. All queries are
// parameterized; no client input is interpolated into SQL text.
type pgStore struct {
	pool *pgxpool.Pool
}

// schemaStatements create the tables and indexes the service needs.
// They run inside one transaction at startup and are safe to repeat.
var schemaStatements = []string{
	`CREATE TABLE IF NOT EXISTS entries (
		seq integer PRIMARY KEY,
		id text NOT NULL UNIQUE,
		title text NOT NULL,
		region text NOT NULL,
		summary text NOT NULL,
		updated_at timestamptz NOT NULL,
		tags text[] NOT NULL DEFAULT '{}'
	)`,
	`CREATE INDEX IF NOT EXISTS entries_canonical_idx
		ON entries (updated_at DESC, id ASC)`,
	`CREATE TABLE IF NOT EXISTS bookmarks (
		seq integer PRIMARY KEY,
		id text NOT NULL UNIQUE,
		entry_id text NOT NULL REFERENCES entries(id),
		user_ref text NOT NULL,
		note text NOT NULL DEFAULT '',
		created_at timestamptz NOT NULL
	)`,
	`CREATE INDEX IF NOT EXISTS bookmarks_entry_idx
		ON bookmarks (entry_id, id)`,
	`CREATE TABLE IF NOT EXISTS idempotency_keys (
		key text NOT NULL,
		entry_id text NOT NULL,
		fingerprint text NOT NULL,
		bookmark_id text NOT NULL,
		recorded_at timestamptz NOT NULL DEFAULT now()
	)`,
	`CREATE INDEX IF NOT EXISTS idempotency_keys_key_idx
		ON idempotency_keys (key)`,
	`CREATE TABLE IF NOT EXISTS service_state (
		name text PRIMARY KEY,
		value bigint NOT NULL
	)`,
}

// openPGStore connects with the pgx driver, migrates the schema and
// seeds the catalog when the entries table is empty. When reset is
// set the tables are truncated first, which the live verification
// path uses to replay from a known state.
func openPGStore(ctx context.Context, databaseURL string, reset bool) (*pgStore, error) {
	poolConfig, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	poolConfig.MaxConns = 8
	poolConfig.MinConns = 1
	poolConfig.MaxConnLifetime = 30 * time.Minute
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("connect postgres: %w", err)
	}
	store := &pgStore{pool: pool}
	if err := store.migrate(ctx, reset); err != nil {
		pool.Close()
		return nil, err
	}
	if err := store.seedIfEmpty(ctx); err != nil {
		pool.Close()
		return nil, err
	}
	return store, nil
}

func (s *pgStore) migrate(ctx context.Context, reset bool) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, statement := range schemaStatements {
		if _, err := tx.Exec(ctx, statement); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	if reset {
		if _, err := tx.Exec(ctx,
			`TRUNCATE idempotency_keys, bookmarks, entries, service_state`); err != nil {
			return fmt.Errorf("reset tables: %w", err)
		}
	}
	return tx.Commit(ctx)
}

// seedIfEmpty installs the deterministic catalog in one batch when
// no entries exist yet, and records the sequence counters the
// insert paths continue from.
func (s *pgStore) seedIfEmpty(ctx context.Context) error {
	var count int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM entries`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	batch := &pgx.Batch{}
	for _, entry := range seedEntries() {
		batch.Queue(
			`INSERT INTO entries (seq, id, title, region, summary, updated_at, tags)
			 VALUES ($1, $2, $3, $4, $5, $6, $7)
			 ON CONFLICT (seq) DO NOTHING`,
			entry.Seq, entry.ID, entry.Title, entry.Region,
			entry.Summary, entry.UpdatedAt, entry.Tags)
	}
	results := tx.SendBatch(ctx, batch)
	for range seedEntries() {
		if _, err := results.Exec(); err != nil {
			results.Close()
			return fmt.Errorf("seed entries: %w", err)
		}
	}
	if err := results.Close(); err != nil {
		return err
	}
	for name, value := range map[string]int64{
		"next_entry_seq": catalogSize + 1,
		"next_mark_seq":  1,
		"insert_ordinal": 0,
	} {
		if _, err := tx.Exec(ctx,
			`INSERT INTO service_state (name, value) VALUES ($1, $2)
			 ON CONFLICT (name) DO NOTHING`, name, value); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *pgStore) Backend() string { return "postgres" }

func (s *pgStore) Close() { s.pool.Close() }

func (s *pgStore) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

func (s *pgStore) Count(ctx context.Context) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM entries`).Scan(&count)
	return count, err
}

const entryColumns = `seq, id, title, region, summary, updated_at, tags`

func scanEntry(row pgx.Row) (Entry, error) {
	var entry Entry
	err := row.Scan(&entry.Seq, &entry.ID, &entry.Title, &entry.Region,
		&entry.Summary, &entry.UpdatedAt, &entry.Tags)
	entry.UpdatedAt = entry.UpdatedAt.UTC()
	return entry, err
}

func (s *pgStore) queryEntries(ctx context.Context, query string, args ...any) ([]Entry, error) {
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		entry, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	return out, rows.Err()
}

// Sorted returns the whole catalog in canonical order. The catalog
// is small by design, and the ordering index keeps this cheap.
func (s *pgStore) Sorted(ctx context.Context) ([]Entry, error) {
	return s.queryEntries(ctx,
		`SELECT `+entryColumns+` FROM entries ORDER BY updated_at DESC, id ASC`)
}

// Page returns one window of the canonical order.
func (s *pgStore) Page(ctx context.Context, offset, limit int) ([]Entry, error) {
	if offset < 0 {
		offset = 0
	}
	if limit < 0 {
		limit = 0
	}
	return s.queryEntries(ctx,
		`SELECT `+entryColumns+` FROM entries
		 ORDER BY updated_at DESC, id ASC LIMIT $1 OFFSET $2`, limit, offset)
}

func (s *pgStore) ByID(ctx context.Context, id string) (Entry, bool, error) {
	entry, err := scanEntry(s.pool.QueryRow(ctx,
		`SELECT `+entryColumns+` FROM entries WHERE id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return Entry{}, false, nil
	}
	if err != nil {
		return Entry{}, false, err
	}
	return entry, true, nil
}

// nextCounter atomically advances one named sequence counter inside
// the caller's transaction and returns the value to use.
func nextCounter(ctx context.Context, tx pgx.Tx, name string) (int64, error) {
	var value int64
	err := tx.QueryRow(ctx,
		`UPDATE service_state SET value = value + 1 WHERE name = $1
		 RETURNING value - 1`, name).Scan(&value)
	return value, err
}

// Create inserts a record with the next sequential identifier. The
// counter row lock serializes concurrent creators.
func (s *pgStore) Create(ctx context.Context, title, region string) (Entry, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Entry{}, err
	}
	defer tx.Rollback(ctx)
	seq, err := nextCounter(ctx, tx, "next_entry_seq")
	if err != nil {
		return Entry{}, err
	}
	ordinal, err := nextCounter(ctx, tx, "insert_ordinal")
	if err != nil {
		return Entry{}, err
	}
	entry := createdEntry(int(seq), int(ordinal)+1, title, region)
	if _, err := tx.Exec(ctx,
		`INSERT INTO entries (seq, id, title, region, summary, updated_at, tags)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		entry.Seq, entry.ID, entry.Title, entry.Region,
		entry.Summary, entry.UpdatedAt, entry.Tags); err != nil {
		return Entry{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Entry{}, err
	}
	return entry, nil
}

func (s *pgStore) Bookmarks(ctx context.Context, entryID string) ([]Bookmark, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT id, entry_id, user_ref, note, created_at FROM bookmarks
		 WHERE entry_id = $1 ORDER BY id ASC`, entryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Bookmark{}
	for rows.Next() {
		var mark Bookmark
		if err := rows.Scan(&mark.ID, &mark.EntryID, &mark.UserRef,
			&mark.Note, &mark.CreatedAt); err != nil {
			return nil, err
		}
		mark.CreatedAt = mark.CreatedAt.UTC()
		out = append(out, mark)
	}
	return out, rows.Err()
}

// AddBookmark stores one bookmark row plus a ledger row recording
// the client supplied key and the request fingerprint.
func (s *pgStore) AddBookmark(ctx context.Context, entryID, userRef, note, key string) (Bookmark, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Bookmark{}, err
	}
	defer tx.Rollback(ctx)
	seq, err := nextCounter(ctx, tx, "next_mark_seq")
	if err != nil {
		return Bookmark{}, err
	}
	mark := Bookmark{
		ID:        bookmarkID(int(seq)),
		EntryID:   entryID,
		UserRef:   userRef,
		Note:      note,
		CreatedAt: bookmarkStamp(int(seq)),
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO bookmarks (seq, id, entry_id, user_ref, note, created_at)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		seq, mark.ID, mark.EntryID, mark.UserRef, mark.Note, mark.CreatedAt); err != nil {
		return Bookmark{}, err
	}
	if strings.TrimSpace(key) != "" {
		if _, err := tx.Exec(ctx,
			`INSERT INTO idempotency_keys (key, entry_id, fingerprint, bookmark_id)
			 VALUES ($1, $2, $3, $4)`,
			key, entryID, bookmarkFingerprint(entryID, userRef, note), mark.ID); err != nil {
			return Bookmark{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Bookmark{}, err
	}
	return mark, nil
}

// bookmarkTotal counts bookmarks across entries for metrics.
func (s *pgStore) bookmarkTotal(ctx context.Context) (int, error) {
	var count int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM bookmarks`).Scan(&count)
	return count, err
}
