package main

import (
	"context"
	"sort"
	"sync"
)

// entryStore is the storage contract behind the HTTP layer. Two
// implementations ship in the workspace: an in memory store seeded
// at startup for local runs, and a Postgres store selected when
// DATABASE_URL is present. Handlers depend only on this interface,
// so both backends serve the same routes and renderings.
type entryStore interface {
	Backend() string
	Count(ctx context.Context) (int, error)
	Sorted(ctx context.Context) ([]Entry, error)
	Page(ctx context.Context, offset, limit int) ([]Entry, error)
	ByID(ctx context.Context, id string) (Entry, bool, error)
	Create(ctx context.Context, title, region string) (Entry, error)
	Bookmarks(ctx context.Context, entryID string) ([]Bookmark, error)
	AddBookmark(ctx context.Context, entryID, userRef, note, key string) (Bookmark, error)
	Ping(ctx context.Context) error
	Close()
}

// memoryStore keeps the catalog and bookmarks in process memory. A
// single mutex guards every field; reads copy records out so
// handlers never share mutable state with the store.
type memoryStore struct {
	mu        sync.Mutex
	entries   []Entry
	bookmarks []Bookmark
	keys      map[string]string
	nextSeq   int
	nextMark  int
	inserts   int
}

// newMemoryStore seeds the deterministic catalog.
func newMemoryStore() *memoryStore {
	return &memoryStore{
		entries:  seedEntries(),
		keys:     map[string]string{},
		nextSeq:  catalogSize + 1,
		nextMark: 1,
	}
}

func (s *memoryStore) Backend() string { return "memory" }

func (s *memoryStore) Close() {}

func (s *memoryStore) Ping(ctx context.Context) error { return ctx.Err() }

func (s *memoryStore) Count(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries), nil
}

// Sorted returns the whole catalog in canonical order.
func (s *memoryStore) Sorted(ctx context.Context) ([]Entry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sortedLocked(), nil
}

func (s *memoryStore) sortedLocked() []Entry {
	out := make([]Entry, len(s.entries))
	for i, entry := range s.entries {
		out[i] = entry.Clone()
	}
	sort.Slice(out, func(i, j int) bool { return canonicalLess(out[i], out[j]) })
	return out
}

// Page returns the window starting at offset in canonical order.
func (s *memoryStore) Page(ctx context.Context, offset, limit int) ([]Entry, error) {
	all, err := s.Sorted(ctx)
	if err != nil {
		return nil, err
	}
	return pageWindow(all, offset, limit), nil
}

func (s *memoryStore) ByID(ctx context.Context, id string) (Entry, bool, error) {
	if err := ctx.Err(); err != nil {
		return Entry{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, entry := range s.entries {
		if entry.ID == id {
			return entry.Clone(), true, nil
		}
	}
	return Entry{}, false, nil
}

// Create appends a record with the next sequential identifier.
func (s *memoryStore) Create(ctx context.Context, title, region string) (Entry, error) {
	if err := ctx.Err(); err != nil {
		return Entry{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inserts++
	entry := createdEntry(s.nextSeq, s.inserts, title, region)
	s.nextSeq++
	s.entries = append(s.entries, entry)
	return entry.Clone(), nil
}

// Bookmarks returns the bookmarks stored for one entry, oldest
// first, which is also identifier order.
func (s *memoryStore) Bookmarks(ctx context.Context, entryID string) ([]Bookmark, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Bookmark{}
	for _, mark := range s.bookmarks {
		if mark.EntryID == entryID {
			out = append(out, mark.Clone())
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// AddBookmark stores one bookmark row and records the client
// supplied key alongside it in the ledger table shape the Postgres
// backend mirrors.
func (s *memoryStore) AddBookmark(ctx context.Context, entryID, userRef, note, key string) (Bookmark, error) {
	if err := ctx.Err(); err != nil {
		return Bookmark{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	mark := Bookmark{
		ID:        bookmarkID(s.nextMark),
		EntryID:   entryID,
		UserRef:   userRef,
		Note:      note,
		CreatedAt: bookmarkStamp(s.nextMark),
	}
	s.nextMark++
	s.bookmarks = append(s.bookmarks, mark)
	if s.keys == nil {
		s.keys = map[string]string{}
	}
	s.keys[mark.ID] = key
	return mark.Clone(), nil
}

// bookmarkTotal reports how many bookmarks exist across entries.
// Metrics and readiness use it as a cheap activity gauge.
func (s *memoryStore) bookmarkTotal() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.bookmarks)
}
