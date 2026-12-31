package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
)

// computeETag derives the validator for one rendered representation
// from the record identity and its update stamp.
func computeETag(entry Entry, profile clientProfile, width int) string {
	seed := fmt.Sprintf("%s|%d", entry.ID, entry.UpdatedAt.Unix())
	sum := sha256.Sum256([]byte(seed))
	return `"` + hex.EncodeToString(sum[:12]) + `"`
}

// setCacheHeaders writes the validator and revalidation policy for
// a detail response.
func setCacheHeaders(w http.ResponseWriter, etag string) {
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, must-revalidate")
	w.Header().Add("Vary", headerClientClass)
	w.Header().Add("Vary", headerClientVersion)
}
