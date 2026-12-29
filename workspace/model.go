package main

import (
	"fmt"
	"time"
)

// Entry is one catalog record served to every client class. The same
// record is rendered differently for desktop, mobile, native and
// legacy v1 clients; the stored form never changes per client.
type Entry struct {
	Seq       int
	ID        string
	Title     string
	Region    string
	Summary   string
	UpdatedAt time.Time
	Tags      []string
}

// Bookmark is a saved entry created through the idempotent write path.
type Bookmark struct {
	ID        string
	EntryID   string
	UserRef   string
	Note      string
	CreatedAt time.Time
}

// imageWidths lists every rendition the media pipeline produces, in
// ascending order. Negotiation picks from this fixed ladder.
var imageWidths = []int{320, 480, 640, 960, 1280, 1600}

// virtualNow is the deterministic clock for the seeded catalog. Every
// timestamp in the fixture data derives from it, so two cold starts
// serve byte identical payloads.
var virtualNow = time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)

var seedRegions = []string{
	"north-ridge", "harborfront", "old-town", "pine-valley",
	"riverbend", "high-desert", "lake-district", "cedar-coast",
}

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

// seedEntries builds the 240 record catalog. Record e-0001 is the most
// recently updated and each later record is 37 minutes older, which
// makes the canonical order (updated_at descending, id ascending)
// equal to ascending sequence order for the seeded set.
func seedEntries() []Entry {
	entries := make([]Entry, 0, 240)
	for seq := 1; seq <= 240; seq++ {
		title := fmt.Sprintf("%s %s %d",
			seedHeads[(seq*7)%len(seedHeads)],
			seedTails[(seq*5)%len(seedTails)],
			seq)
		region := seedRegions[(seq*3)%len(seedRegions)]
		entries = append(entries, Entry{
			Seq:       seq,
			ID:        fmt.Sprintf("e-%04d", seq),
			Title:     title,
			Region:    region,
			Summary:   fmt.Sprintf("Field notes for %s in the %s area, stop %d on the shared route.", title, region, seq),
			UpdatedAt: virtualNow.Add(-time.Duration(seq) * 37 * time.Minute),
			Tags: []string{
				seedTags[seq%len(seedTags)],
				seedTags[(seq+3)%len(seedTags)],
			},
		})
	}
	return entries
}

func imageURL(entryID string, width int) string {
	return fmt.Sprintf("/img/%s/%d.jpg", entryID, width)
}
