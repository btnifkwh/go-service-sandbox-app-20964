package main

import (
	"net/http"
	"sort"
	"strings"
)

// regionStat aggregates catalog records for one region. The
// regions endpoint serves these to map and browse clients that
// group the field guide by area before paging individual records.
type regionStat struct {
	Slug    string `json:"slug"`
	Label   string `json:"label"`
	Stops   int    `json:"stops"`
	Entries int    `json:"entries"`
	Newest  string `json:"newest_entry_id"`
}

// regionStats folds a canonically ordered catalog into per region
// aggregates. Because input order is newest first, the first record
// seen for a region is its newest.
func regionStats(entries []Entry) []regionStat {
	bySlug := map[string]*regionStat{}
	order := []string{}
	for _, entry := range entries {
		stat, seen := bySlug[entry.Region]
		if !seen {
			label := entry.Region
			stops := 0
			if info, known := knownRegion(entry.Region); known {
				label = info.Label
				stops = info.Stops
			}
			stat = &regionStat{Slug: entry.Region, Label: label, Stops: stops, Newest: entry.ID}
			bySlug[entry.Region] = stat
			order = append(order, entry.Region)
		}
		stat.Entries++
	}
	out := make([]regionStat, 0, len(order))
	for _, slug := range order {
		out = append(out, *bySlug[slug])
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Entries != out[j].Entries {
			return out[i].Entries > out[j].Entries
		}
		return out[i].Slug < out[j].Slug
	})
	return out
}

// tagCounts counts tag usage across the catalog for browse facets.
func tagCounts(entries []Entry) map[string]int {
	counts := map[string]int{}
	for _, entry := range entries {
		for _, tag := range entry.Tags {
			counts[tag]++
		}
	}
	return counts
}

// topTags returns the most used tags, ties resolved alphabetically so
// facet ordering is stable between requests.
func topTags(entries []Entry, limit int) []string {
	counts := tagCounts(entries)
	tags := make([]string, 0, len(counts))
	for tag := range counts {
		tags = append(tags, tag)
	}
	sort.Slice(tags, func(i, j int) bool {
		if counts[tags[i]] != counts[tags[j]] {
			return counts[tags[i]] > counts[tags[j]]
		}
		return tags[i] < tags[j]
	})
	if limit > 0 && len(tags) > limit {
		tags = tags[:limit]
	}
	return tags
}

// searchEntries filters records by a case insensitive substring over
// title, region and summary. It backs operator tooling rather than
// the public list contract, which stays order based.
func searchEntries(entries []Entry, query string) []Entry {
	needle := strings.ToLower(strings.TrimSpace(query))
	if needle == "" {
		return entries
	}
	out := []Entry{}
	for _, entry := range entries {
		haystack := strings.ToLower(entry.Title + " " + entry.Region + " " + entry.Summary)
		if strings.Contains(haystack, needle) {
			out = append(out, entry)
		}
	}
	return out
}

// regionsHandler serves region aggregates plus the leading tags.
func (a *app) regionsHandler(w http.ResponseWriter, r *http.Request) {
	entries, err := a.store.Sorted(r.Context())
	if err != nil {
		a.writeInternal(w, r, err)
		return
	}
	if query := r.URL.Query().Get("q"); query != "" {
		entries = searchEntries(entries, query)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"regions":  regionStats(entries),
		"top_tags": topTags(entries, 8),
		"entries":  len(entries),
	})
}
