package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// app wires the store to the HTTP routes. One process serves desktop
// browsers, mobile browsers, native clients and the legacy v1 build;
// the differences are meant to be handled here, in one place.
type app struct {
	store *store
}

func newApp() *app {
	return &app{store: newStore()}
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.health)
	mux.HandleFunc("GET /v1/entries", a.listEntries)
	mux.HandleFunc("POST /v1/entries", a.createEntry)
	mux.HandleFunc("GET /v1/entries/{id}", a.getEntry)
	mux.HandleFunc("POST /v1/entries/{id}/bookmarks", a.createBookmark)
	mux.HandleFunc("GET /v1/entries/{id}/bookmarks", a.listBookmarks)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// writeError is the current error path: a plain text line. Clients
// have asked for a machine readable envelope, but that work is part
// of the task described in instruction.md.
func writeError(w http.ResponseWriter, status int, message string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	fmt.Fprintln(w, message)
}

func (a *app) health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"entries": a.store.count(),
	})
}

// renderEntry produces the current v2 shape for every caller. The
// timestamp is rendered in the operations timezone and the image is
// always the largest rendition, whatever the client asked for.
func renderEntry(e Entry) map[string]any {
	opsZone := time.FixedZone("OPS", 8*60*60)
	return map[string]any{
		"id":         e.ID,
		"title":      e.Title,
		"region":     e.Region,
		"summary":    e.Summary,
		"updated_at": e.UpdatedAt.In(opsZone).Format("2006-01-02T15:04:05-07:00"),
		"image": map[string]any{
			"url":   imageURL(e.ID, 1600),
			"width": 1600,
		},
		"tags": e.Tags,
	}
}

// The cursor currently encodes a plain row offset. That reads fine on
// a static catalog and drifts as soon as a record is inserted while
// a client is paging.
func encodeCursor(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(offset)))
}

func decodeCursor(raw string) (int, error) {
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(string(decoded))
}

func (a *app) listEntries(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 20
	if raw := q.Get("limit"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	offset := 0
	if raw := q.Get("cursor"); raw != "" {
		parsed, err := decodeCursor(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad cursor")
			return
		}
		offset = parsed
	}
	all := a.store.sorted()
	if offset > len(all) {
		offset = len(all)
	}
	end := offset + limit
	if end > len(all) {
		end = len(all)
	}
	items := []map[string]any{}
	for _, e := range all[offset:end] {
		items = append(items, renderEntry(e))
	}
	var next any
	if end < len(all) {
		next = encodeCursor(end)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":       items,
		"next_cursor": next,
		"page_size":   len(items),
		"total_hint":  len(all),
	})
}

func (a *app) getEntry(w http.ResponseWriter, r *http.Request) {
	e, ok := a.store.byID(r.PathValue("id"))
	if !ok {
		writeError(w, http.StatusNotFound, "entry not found")
		return
	}
	writeJSON(w, http.StatusOK, renderEntry(e))
}

type createEntryRequest struct {
	Title  string `json:"title"`
	Region string `json:"region"`
}

func (a *app) createEntry(w http.ResponseWriter, r *http.Request) {
	var req createEntryRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Title) == "" {
		writeError(w, http.StatusBadRequest, "title is required")
		return
	}
	region := req.Region
	if region == "" {
		region = "old-town"
	}
	e := a.store.create(strings.TrimSpace(req.Title), region)
	writeJSON(w, http.StatusCreated, renderEntry(e))
}

type bookmarkRequest struct {
	UserRef string `json:"user_ref"`
	Note    string `json:"note"`
}

func renderBookmark(b Bookmark, replayed bool) map[string]any {
	opsZone := time.FixedZone("OPS", 8*60*60)
	return map[string]any{
		"bookmark_id": b.ID,
		"entry_id":    b.EntryID,
		"user_ref":    b.UserRef,
		"note":        b.Note,
		"created_at":  b.CreatedAt.In(opsZone).Format("2006-01-02T15:04:05-07:00"),
		"replayed":    replayed,
	}
}

func (a *app) createBookmark(w http.ResponseWriter, r *http.Request) {
	entryID := r.PathValue("id")
	if _, ok := a.store.byID(entryID); !ok {
		writeError(w, http.StatusNotFound, "entry not found")
		return
	}
	var req bookmarkRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.UserRef) == "" {
		writeError(w, http.StatusBadRequest, "user_ref is required")
		return
	}
	// The Idempotency-Key header is read so the route shape matches
	// the contract, but nothing deduplicates on it yet.
	b := a.store.addBookmark(entryID, strings.TrimSpace(req.UserRef), req.Note, r.Header.Get("Idempotency-Key"))
	writeJSON(w, http.StatusCreated, renderBookmark(b, false))
}

func (a *app) listBookmarks(w http.ResponseWriter, r *http.Request) {
	entryID := r.PathValue("id")
	if _, ok := a.store.byID(entryID); !ok {
		writeError(w, http.StatusNotFound, "entry not found")
		return
	}
	marks := a.store.bookmarksFor(entryID)
	items := []map[string]any{}
	for _, b := range marks {
		items = append(items, renderBookmark(b, false))
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
		"count": len(items),
	})
}
