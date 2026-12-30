package main

import (
	"fmt"
	"strings"
	"time"
)

// Entry is one catalog record served to every client class. The
// stored form is shared; each client generation renders it through
// its own field layout at response time.
type Entry struct {
	Seq       int
	ID        string
	Title     string
	Region    string
	Summary   string
	UpdatedAt time.Time
	Tags      []string
}

// Clone returns a copy whose tag slice is independent of the
// original, so callers can hold a record while the store mutates.
func (e Entry) Clone() Entry {
	out := e
	if e.Tags != nil {
		out.Tags = append([]string(nil), e.Tags...)
	}
	return out
}

// Bookmark is a saved entry created through the bookmark write path.
type Bookmark struct {
	ID        string
	EntryID   string
	UserRef   string
	Note      string
	CreatedAt time.Time
}

// Clone mirrors Entry.Clone for bookmark records.
func (b Bookmark) Clone() Bookmark { return b }

// regionInfo describes one catalog region: the slug stored on
// records, a display label for operators, and the route stop count
// the field guide assigns to the area.
type regionInfo struct {
	Slug  string
	Label string
	Stops int
}

// regionCatalog lists every region the seeded catalog draws from.
// Records created through the API may name any of these slugs; an
// unlisted region is stored verbatim so partner feeds keep working.
var regionCatalog = []regionInfo{
	{Slug: "north-ridge", Label: "North Ridge", Stops: 34},
	{Slug: "harborfront", Label: "Harborfront", Stops: 29},
	{Slug: "old-town", Label: "Old Town", Stops: 41},
	{Slug: "pine-valley", Label: "Pine Valley", Stops: 26},
	{Slug: "riverbend", Label: "Riverbend", Stops: 31},
	{Slug: "high-desert", Label: "High Desert", Stops: 22},
	{Slug: "lake-district", Label: "Lake District", Stops: 28},
	{Slug: "cedar-coast", Label: "Cedar Coast", Stops: 29},
}

// knownRegion reports whether a slug belongs to the seeded catalog
// and returns its display label when it does.
func knownRegion(slug string) (regionInfo, bool) {
	for _, region := range regionCatalog {
		if region.Slug == slug {
			return region, true
		}
	}
	return regionInfo{}, false
}

// defaultRegion is assigned to records created without a region.
const defaultRegion = "old-town"

// normalizeRegion trims and lowercases a client supplied region,
// falling back to the default when nothing usable remains.
func normalizeRegion(raw string) string {
	slug := strings.ToLower(strings.TrimSpace(raw))
	slug = strings.ReplaceAll(slug, " ", "-")
	if slug == "" {
		return defaultRegion
	}
	if len(slug) > 64 {
		slug = slug[:64]
	}
	return slug
}

// canonicalLess orders records for every list response: most
// recently updated first, identifier ascending as the tie breaker.
// All backends and renderers share this single definition.
func canonicalLess(a, b Entry) bool {
	if !a.UpdatedAt.Equal(b.UpdatedAt) {
		return a.UpdatedAt.After(b.UpdatedAt)
	}
	return a.ID < b.ID
}

// entryID formats the sequential identifier for a catalog position.
func entryID(seq int) string { return fmt.Sprintf("e-%04d", seq) }

// bookmarkID formats the sequential identifier for a bookmark.
func bookmarkID(seq int) string { return fmt.Sprintf("b-%04d", seq) }

// parseEntrySeq extracts the numeric position from an identifier of
// the seeded form. Records outside that form report ok=false.
func parseEntrySeq(id string) (int, bool) {
	var seq int
	if _, err := fmt.Sscanf(id, "e-%04d", &seq); err != nil {
		return 0, false
	}
	if entryID(seq) != id {
		return 0, false
	}
	return seq, true
}

// virtualNow is the deterministic clock for the seeded catalog.
// Every fixture timestamp derives from it, so two cold starts serve
// identical payloads and report hashes reproduce.
var virtualNow = time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)

// catalogSize is the number of records the seed installs.
const catalogSize = 240
