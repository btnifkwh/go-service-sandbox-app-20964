package main

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

// store holds the catalog and every bookmark in memory. The seeded
// catalog is rebuilt on each start, so a cold container and a local
// run serve the same records.
type store struct {
	mu        sync.Mutex
	entries   []Entry
	bookmarks []Bookmark
	nextSeq   int
	nextMark  int
	inserts   int
}

func newStore() *store {
	return &store{
		entries:  seedEntries(),
		nextSeq:  241,
		nextMark: 1,
	}
}

func (s *store) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.entries)
}

// sorted returns the catalog in canonical order: most recently
// updated first, id ascending as the tie breaker.
func (s *store) sorted() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Entry, len(s.entries))
	copy(out, s.entries)
	sort.Slice(out, func(i, j int) bool {
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *store) byID(id string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.entries {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

func (s *store) create(title, region string) Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.inserts++
	e := Entry{
		Seq:       s.nextSeq,
		ID:        fmt.Sprintf("e-%04d", s.nextSeq),
		Title:     title,
		Region:    region,
		Summary:   fmt.Sprintf("Field notes for %s in the %s area, added after launch.", title, region),
		UpdatedAt: virtualNow.Add(time.Duration(s.inserts) * time.Minute),
		Tags:      []string{"walking", "history"},
	}
	s.nextSeq++
	s.entries = append(s.entries, e)
	return e
}

// addBookmark appends a bookmark. Callers pass the client supplied
// idempotency key through, but the current build does not look at it,
// so a weak network retry stores a second copy.
func (s *store) addBookmark(entryID, userRef, note, idempotencyKey string) Bookmark {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := Bookmark{
		ID:        fmt.Sprintf("b-%04d", s.nextMark),
		EntryID:   entryID,
		UserRef:   userRef,
		Note:      note,
		CreatedAt: virtualNow.Add(time.Duration(s.nextMark) * time.Minute),
	}
	s.nextMark++
	s.bookmarks = append(s.bookmarks, b)
	return b
}

func (s *store) bookmarksFor(entryID string) []Bookmark {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Bookmark{}
	for _, b := range s.bookmarks {
		if b.EntryID == entryID {
			out = append(out, b)
		}
	}
	return out
}
