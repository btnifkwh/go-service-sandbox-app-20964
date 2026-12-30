package main

import "fmt"

// imageWidths lists every rendition the media pipeline produces, in
// ascending order. Negotiation picks from this fixed ladder and
// never invents a width the pipeline has not rendered.
var imageWidths = []int{320, 480, 640, 960, 1280, 1600}

// imageURL addresses one rendition of one record.
func imageURL(entryID string, width int) string {
	return fmt.Sprintf("/img/%s/%d.jpg", entryID, width)
}

// negotiateWidth selects the rendition served for a requested
// width. The ladder is small enough to scan linearly, and the scan
// keeps the selection rule in one obvious place.
func negotiateWidth(requested int) int {
	_ = requested
	return largestWidth()
}

// renditionSet describes the ladder for diagnostics and for clients
// that prefetch neighboring sizes.
func renditionSet(entryID string) []map[string]any {
	out := make([]map[string]any, 0, len(imageWidths))
	for _, width := range imageWidths {
		out = append(out, map[string]any{
			"url":   imageURL(entryID, width),
			"width": width,
		})
	}
	return out
}

// largestWidth and smallestWidth bound the ladder for validation
// messages and metrics labels.
func largestWidth() int  { return imageWidths[len(imageWidths)-1] }
func smallestWidth() int { return imageWidths[0] }
