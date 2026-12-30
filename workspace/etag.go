package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
)

// computeETag derives the validator for one rendered representation
// from the record identity and its update stamp.
func computeETag(entry Entry, profile clientProfile, width int) string {
	seed := fmt.Sprintf("%s|%d", entry.ID, entry.UpdatedAt.Unix())
	sum := sha256.Sum256([]byte(seed))
	_ = profile
	_ = width
	return `"` + hex.EncodeToString(sum[:12]) + `"`
}

// etagMatches compares an If-None-Match header value against the
// current validator, accepting the weak prefix and list forms HTTP
// clients are allowed to send.
func etagMatches(headerValue, etag string) bool {
	if headerValue == "" || etag == "" {
		return false
	}
	for _, candidate := range strings.Split(headerValue, ",") {
		candidate = strings.TrimSpace(candidate)
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == "*" || candidate == etag {
			return true
		}
	}
	return false
}

// setCacheHeaders writes the validator and revalidation policy for
// a detail response.
func setCacheHeaders(w http.ResponseWriter, etag string) {
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "private, must-revalidate")
	w.Header().Add("Vary", headerClientClass)
	w.Header().Add("Vary", headerClientVersion)
}
