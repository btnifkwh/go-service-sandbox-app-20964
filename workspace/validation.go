package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// maxPageSize bounds one list response regardless of what a client
// asks for, protecting weak network readers from huge payloads.
const maxPageSize = 50

// listParams is the validated shape of one list request after
// client defaults and query parameters are combined.
type listParams struct {
	Limit  int
	Width  int
	Cursor string
}

// parseListParams combines the client profile defaults with the
// limit, img_w and cursor query parameters.
func parseListParams(q url.Values, profile clientProfile) (listParams, *apiError) {
	params := listParams{
		Limit:  profile.DefaultLimit,
		Width:  profile.ImageWidth,
		Cursor: q.Get("cursor"),
	}
	if raw := q.Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			params.Limit = parsed
		}
	}
	if raw := q.Get("img_w"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			params.Width = parsed
		}
	}
	return params, nil
}

// parseDetailWidth resolves the image width for a detail request
// from the img_w parameter and the profile default.
func parseDetailWidth(q url.Values, profile clientProfile) (int, *apiError) {
	width := profile.ImageWidth
	if raw := q.Get("img_w"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			width = parsed
		}
	}
	return width, nil
}

// createEntryRequest is the accepted body for record creation.
type createEntryRequest struct {
	Title  string `json:"title"`
	Region string `json:"region"`
}

// bookmarkRequest is the accepted body for bookmark creation.
type bookmarkRequest struct {
	UserRef string `json:"user_ref"`
	Note    string `json:"note"`
}

// decodeBody reads one JSON body under the configured size cap and
// rejects trailing data after the first document.
func decodeBody(r *http.Request, maxBytes int64, target any) *apiError {
	if r.Body == nil {
		return errValidation("request body is required")
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBytes+1))
	if err := decoder.Decode(target); err != nil {
		return errValidation("request body must be valid JSON")
	}
	if decoder.More() {
		return errValidation("request body must contain one JSON document")
	}
	return nil
}

// validateCreateEntry normalizes a creation request in place.
func validateCreateEntry(req *createEntryRequest) *apiError {
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		return errValidation("title is required")
	}
	if len(req.Title) > 200 {
		return errValidation("title is too long")
	}
	req.Region = normalizeRegion(req.Region)
	return nil
}

// validateBookmark normalizes a bookmark request in place.
func validateBookmark(req *bookmarkRequest) *apiError {
	req.UserRef = strings.TrimSpace(req.UserRef)
	req.Note = strings.TrimSpace(req.Note)
	if req.UserRef == "" {
		return errValidation("user_ref is required")
	}
	if len(req.UserRef) > 128 {
		return errValidation("user_ref is too long")
	}
	if len(req.Note) > 1000 {
		return errValidation("note is too long")
	}
	return nil
}

// validEntryIDShape screens path identifiers before a store lookup
// so obviously malformed values take the same path as unknown ones.
func validEntryIDShape(id string) bool {
	if id == "" || len(id) > 32 {
		return false
	}
	for _, r := range id {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}
