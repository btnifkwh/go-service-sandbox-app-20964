package main

import (
	"fmt"
	"time"
)

// The seed word lists combine into deterministic record titles. The
// strides used below are coprime with the list lengths, which spreads
// combinations evenly across the catalog instead of repeating blocks.
var seedHeads = []string{
	"Quiet", "Amber", "Northern", "Hidden", "Golden", "Velvet",
	"Stone", "Willow", "Copper", "Misty", "Sunlit", "Frozen",
}

var seedTails = []string{
	"Lookout", "Crossing", "Terrace", "Hollow", "Summit", "Market",
	"Garden", "Harbor", "Trailhead", "Archive", "Observatory", "Ford",
}

var seedTags = []string{
	"walking", "photography", "family", "history",
	"food", "wildlife", "cycling", "stargazing",
}

// seedInterval spaces seeded records in time. Record e-0001 is the
// most recently updated and each later record is one interval older,
// which makes canonical order equal to ascending sequence order for
// the seeded set.
const seedInterval = 37 * time.Minute

// seedEntry builds the record at one catalog position. It is a pure
// function of the position, shared by the memory store, the Postgres
// seeder and the readiness self check.
func seedEntry(seq int) Entry {
	title := fmt.Sprintf("%s %s %d",
		seedHeads[(seq*7)%len(seedHeads)],
		seedTails[(seq*5)%len(seedTails)],
		seq)
	region := regionCatalog[(seq*3)%len(regionCatalog)].Slug
	return Entry{
		Seq:    seq,
		ID:     entryID(seq),
		Title:  title,
		Region: region,
		Summary: fmt.Sprintf(
			"Field notes for %s in the %s area, stop %d on the shared route.",
			title, region, seq),
		UpdatedAt: virtualNow.Add(-time.Duration(seq) * seedInterval),
		Tags: []string{
			seedTags[seq%len(seedTags)],
			seedTags[(seq+3)%len(seedTags)],
		},
	}
}

// seedEntries builds the full seeded catalog in sequence order.
func seedEntries() []Entry {
	entries := make([]Entry, 0, catalogSize)
	for seq := 1; seq <= catalogSize; seq++ {
		entries = append(entries, seedEntry(seq))
	}
	return entries
}

// seedDigest folds the seeded identifiers and timestamps into one
// short fingerprint. Readiness reporting uses it to show that two
// backends installed the same catalog without dumping every record.
func seedDigest(entries []Entry) string {
	var acc uint64 = 1469598103934665603
	for _, entry := range entries {
		for _, r := range entry.ID {
			acc ^= uint64(r)
			acc *= 1099511628211
		}
		acc ^= uint64(entry.UpdatedAt.Unix())
		acc *= 1099511628211
	}
	return fmt.Sprintf("%016x", acc)
}

// createdEntry builds a record inserted through the API. Inserts are
// timestamped just after the virtual clock, one minute apart in
// arrival order, so a new record sorts ahead of the seeded catalog
// and successive inserts keep a stable relative order.
func createdEntry(seq, insertOrdinal int, title, region string) Entry {
	return Entry{
		Seq:    seq,
		ID:     entryID(seq),
		Title:  title,
		Region: region,
		Summary: fmt.Sprintf(
			"Field notes for %s in the %s area, added after launch.",
			title, region),
		UpdatedAt: virtualNow.Add(time.Duration(insertOrdinal) * time.Minute),
		Tags:      []string{"walking", "history"},
	}
}

// bookmarkStamp assigns creation times to bookmarks from the same
// virtual clock family, one minute per stored bookmark, keeping
// replayed responses byte stable across restarts of a seeded store.
func bookmarkStamp(ordinal int) time.Time {
	return virtualNow.Add(time.Duration(ordinal) * time.Minute)
}
