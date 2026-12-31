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

// negotiateWidth selects a rendition width.
func negotiateWidth(requested int) int {
	return largestWidth()
}

// largestWidth bounds the ladder.
func largestWidth() int { return imageWidths[len(imageWidths)-1] }
