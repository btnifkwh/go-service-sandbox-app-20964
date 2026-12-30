package main

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"
)

// bookmarkFingerprint hashes the semantic content of a bookmark
// write. Two writes with the same key and the same fingerprint are
// the same logical operation; the same key with a different
// fingerprint is a client error.
func bookmarkFingerprint(entryID, userRef, note string) string {
	sum := sha256.Sum256([]byte(strings.Join(
		[]string{entryID, userRef, note}, "\x00")))
	return hex.EncodeToString(sum[:])
}

// ledgerRecord is one remembered bookmark write.
type ledgerRecord struct {
	Fingerprint string
	Bookmark    Bookmark
}

// idempotencyLedger remembers bookmark writes by client supplied
// key for the life of the process. The Postgres backend mirrors the
// same records into its idempotency_keys table, and Redis keeps an
// operator visible copy when configured.
type idempotencyLedger struct {
	mu      sync.Mutex
	records map[string]ledgerRecord
}

func newIdempotencyLedger() *idempotencyLedger {
	return &idempotencyLedger{records: map[string]ledgerRecord{}}
}

// lookup returns the remembered record for a key, if any.
func (l *idempotencyLedger) lookup(key string) (ledgerRecord, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	record, ok := l.records[key]
	return record, ok
}

// record stores the outcome of a bookmark write under its key.
func (l *idempotencyLedger) record(key, fingerprint string, mark Bookmark) {
	if strings.TrimSpace(key) == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.records[key] = ledgerRecord{Fingerprint: fingerprint, Bookmark: mark.Clone()}
}

// size reports how many keys the ledger currently remembers.
func (l *idempotencyLedger) size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.records)
}

// normalizeKey trims a client supplied key and bounds its length so
// a pathological header cannot grow the ledger without limit.
func normalizeKey(raw string) string {
	key := strings.TrimSpace(raw)
	if len(key) > 200 {
		key = key[:200]
	}
	return key
}
