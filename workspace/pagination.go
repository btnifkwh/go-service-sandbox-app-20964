package main

import (
	"encoding/base64"
	"errors"
	"strconv"
)

// errInvalidCursor marks cursor values the service cannot honor.
// Handlers translate it into the client facing error shape.
var errInvalidCursor = errors.New("invalid cursor")

// encodeCursor serializes a paging position into the opaque token
// clients echo back on the next request. Clients must treat the
// value as opaque; its layout is a server implementation detail.
func encodeCursor(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(offset)))
}

// decodeCursor parses a client supplied token back into a paging
// position. Malformed values are rejected rather than guessed at.
func decodeCursor(raw string) (int, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return 0, errInvalidCursor
	}
	offset, err := strconv.Atoi(string(decoded))
	if err != nil || offset < 0 {
		return 0, errInvalidCursor
	}
	return offset, nil
}

// pageWindow slices one page out of a canonically ordered catalog,
// clamping both ends so callers can pass unchecked offsets.
func pageWindow(all []Entry, offset, limit int) []Entry {
	if offset < 0 {
		offset = 0
	}
	if offset > len(all) {
		offset = len(all)
	}
	end := offset + limit
	if end > len(all) || end < offset {
		end = len(all)
	}
	out := make([]Entry, end-offset)
	copy(out, all[offset:end])
	return out
}

// nextOffset reports the position a follow up page starts from and
// whether any records remain beyond the current window.
func nextOffset(offset, returned, total int) (int, bool) {
	next := offset + returned
	return next, next < total
}
