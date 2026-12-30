package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
)

// app wires configuration, storage, cache, metrics and the
// idempotency ledger to the HTTP routes. One process serves desktop
// browsers, mobile browsers, native clients and the legacy build;
// client differences are resolved per request from headers.
type app struct {
	cfg     config
	store   entryStore
	cache   *cacheClient
	metrics *metricsRegistry
	ledger  *idempotencyLedger
	logger  *log.Logger
}

// newApp assembles the application from its parts. The cache may be
// nil, in which case every cache call is a no op.
func newApp(cfg config, store entryStore, cache *cacheClient) *app {
	return &app{
		cfg:     cfg,
		store:   store,
		cache:   cache,
		metrics: newMetricsRegistry(),
		ledger:  newIdempotencyLedger(),
		logger:  log.New(os.Stderr, "", log.LstdFlags),
	}
}

func (a *app) logf(format string, args ...any) {
	a.logger.Output(2, fmt.Sprintf(format, args...))
}

// routes builds the route table and wraps it in the middleware
// chain. Method and path patterns come from the standard library
// mux, which also answers unmatched combinations.
func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", a.healthHandler)
	mux.HandleFunc("GET /readyz", a.readyHandler)
	mux.HandleFunc("GET /metrics", a.metricsHandler)
	mux.HandleFunc("GET /v1/regions", a.regionsHandler)
	mux.HandleFunc("GET /v1/entries", a.listEntries)
	mux.HandleFunc("POST /v1/entries", a.createEntry)
	mux.HandleFunc("GET /v1/entries/{id}", a.getEntry)
	mux.HandleFunc("POST /v1/entries/{id}/bookmarks", a.createBookmark)
	mux.HandleFunc("GET /v1/entries/{id}/bookmarks", a.listBookmarks)
	return a.chain(mux)
}

// listEntries serves one page of the catalog in canonical order for
// the requesting client profile.
func (a *app) listEntries(w http.ResponseWriter, r *http.Request) {
	profile := resolveProfile(r)
	params, apiErr := parseListParams(r.URL.Query(), profile)
	if apiErr != nil {
		writeError(w, r, apiErr)
		return
	}
	offset := 0
	if params.Cursor != "" {
		parsed, err := decodeCursor(params.Cursor)
		if err != nil {
			writeError(w, r, newAPIError(http.StatusBadRequest,
				codeInvalidCursor, "cursor is not valid"))
			return
		}
		offset = parsed
	}
	total, err := a.store.Count(r.Context())
	if err != nil {
		a.writeInternal(w, r, err)
		return
	}
	page, err := a.store.Page(r.Context(), offset, params.Limit)
	if err != nil {
		a.writeInternal(w, r, err)
		return
	}
	items := make([]map[string]any, 0, len(page))
	for _, entry := range page {
		items = append(items, renderEntry(entry, profile, params.Width))
	}
	var nextCursor any
	if next, more := nextOffset(offset, len(page), total); more {
		nextCursor = encodeCursor(next)
	}
	writeJSON(w, http.StatusOK, renderList(items, nextCursor, total))
}

// getEntry serves one record, consulting the rendered payload cache
// before rendering and storing the result for the next reader.
func (a *app) getEntry(w http.ResponseWriter, r *http.Request) {
	profile := resolveProfile(r)
	width, apiErr := parseDetailWidth(r.URL.Query(), profile)
	if apiErr != nil {
		writeError(w, r, apiErr)
		return
	}
	id := r.PathValue("id")
	if !validEntryIDShape(id) {
		writeError(w, r, errNotFound("entry"))
		return
	}
	entry, ok, err := a.store.ByID(r.Context(), id)
	if err != nil {
		a.writeInternal(w, r, err)
		return
	}
	if !ok {
		writeError(w, r, errNotFound("entry"))
		return
	}
	etag := computeETag(entry, profile, width)
	setCacheHeaders(w, etag)
	key := detailKey(entry.ID, profile.Name, negotiateWidth(width))
	if raw, hit := a.cache.GetDetail(r.Context(), key); hit {
		a.cache.IncrCounter(r.Context(), "detail_hits")
		writeRawJSON(w, http.StatusOK, raw)
		return
	}
	a.cache.IncrCounter(r.Context(), "detail_misses")
	payload := renderEntry(entry, profile, width)
	if raw, err := json.Marshal(payload); err == nil {
		a.cache.SetDetail(r.Context(), key, raw)
	}
	writeJSON(w, http.StatusOK, payload)
}

// createEntry adds one record to the catalog and returns it in the
// requesting profile rendering.
func (a *app) createEntry(w http.ResponseWriter, r *http.Request) {
	profile := resolveProfile(r)
	var req createEntryRequest
	if apiErr := decodeBody(r, a.cfg.MaxBodyBytes, &req); apiErr != nil {
		writeError(w, r, apiErr)
		return
	}
	if apiErr := validateCreateEntry(&req); apiErr != nil {
		writeError(w, r, apiErr)
		return
	}
	entry, err := a.store.Create(r.Context(), req.Title, req.Region)
	if err != nil {
		a.writeInternal(w, r, err)
		return
	}
	if info, known := knownRegion(entry.Region); known {
		a.logf("entry created id=%s region=%s label=%q", entry.ID, entry.Region, info.Label)
	}
	a.cache.IncrCounter(r.Context(), "entry_creates")
	writeJSON(w, http.StatusCreated, renderEntry(entry, profile, profile.ImageWidth))
}
