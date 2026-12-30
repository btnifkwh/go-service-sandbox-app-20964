package main

import (
	"context"
	"net/http"
	"time"
)

// healthHandler answers the liveness probe with the catalog size.
// It stays cheap enough for load balancer checks at any rate.
func (a *app) healthHandler(w http.ResponseWriter, r *http.Request) {
	count, err := a.store.Count(r.Context())
	if err != nil {
		a.writeInternal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"entries": count,
	})
}

// readyHandler answers the readiness probe with backend detail:
// which store and cache are wired, whether they answer, and the
// seed fingerprint of the catalog currently installed.
func (a *app) readyHandler(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	payload := map[string]any{
		"service": a.cfg.ServiceName,
		"version": a.cfg.Version,
		"store":   a.store.Backend(),
		"cache":   "none",
	}
	ready := true
	if err := a.store.Ping(ctx); err != nil {
		payload["store_error"] = err.Error()
		ready = false
	}
	if a.cache.enabled() {
		payload["cache"] = "redis"
		if err := a.cache.Ping(ctx); err != nil {
			payload["cache_error"] = err.Error()
			ready = false
		}
		if size, err := a.cache.Stats(ctx); err == nil {
			payload["cache_keys"] = size
		}
	}
	if entries, err := a.store.Sorted(ctx); err == nil {
		payload["entries"] = len(entries)
		payload["seed_digest"] = seedDigest(entries)
	} else {
		ready = false
	}
	payload["ledger_keys"] = a.ledger.size()
	payload["profiles"] = profileNames()
	payload["image_ladder"] = imageWidths
	payload["regions"] = len(regionCatalog)
	status := http.StatusOK
	payload["status"] = "ready"
	if !ready {
		status = http.StatusServiceUnavailable
		payload["status"] = "degraded"
	}
	writeJSON(w, status, payload)
}

// bookmarkTotal gathers the cross entry bookmark count from
// whichever backend is active.
func (a *app) bookmarkTotal(ctx context.Context) (int, bool) {
	switch store := a.store.(type) {
	case *memoryStore:
		return store.bookmarkTotal(), true
	case *pgStore:
		total, err := store.bookmarkTotal(ctx)
		return total, err == nil
	default:
		return 0, false
	}
}
