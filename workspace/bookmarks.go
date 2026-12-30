package main

import (
	"net/http"
)

// createBookmark stores one bookmark for an entry. Weak network
// clients retry writes, so the request carries an Idempotency-Key
// header that the ledger records alongside the stored bookmark.
func (a *app) createBookmark(w http.ResponseWriter, r *http.Request) {
	entryID := r.PathValue("id")
	if !validEntryIDShape(entryID) {
		writeError(w, r, errNotFound("entry"))
		return
	}
	if _, ok, err := a.store.ByID(r.Context(), entryID); err != nil {
		a.writeInternal(w, r, err)
		return
	} else if !ok {
		writeError(w, r, errNotFound("entry"))
		return
	}
	var req bookmarkRequest
	if apiErr := decodeBody(r, a.cfg.MaxBodyBytes, &req); apiErr != nil {
		writeError(w, r, apiErr)
		return
	}
	if apiErr := validateBookmark(&req); apiErr != nil {
		writeError(w, r, apiErr)
		return
	}
	key := normalizeKey(r.Header.Get(headerIdempotency))
	mark, err := a.store.AddBookmark(r.Context(), entryID, req.UserRef, req.Note, key)
	if err != nil {
		a.writeInternal(w, r, err)
		return
	}
	fingerprint := bookmarkFingerprint(entryID, req.UserRef, req.Note)
	a.ledger.record(key, fingerprint, mark)
	a.cache.MirrorBookmarkKey(r.Context(), key, fingerprint, mark.ID)
	a.cache.IncrCounter(r.Context(), "bookmark_writes")
	writeJSON(w, http.StatusCreated, renderBookmark(mark, false))
}

// listBookmarks returns every bookmark stored for one entry.
func (a *app) listBookmarks(w http.ResponseWriter, r *http.Request) {
	entryID := r.PathValue("id")
	if !validEntryIDShape(entryID) {
		writeError(w, r, errNotFound("entry"))
		return
	}
	if _, ok, err := a.store.ByID(r.Context(), entryID); err != nil {
		a.writeInternal(w, r, err)
		return
	} else if !ok {
		writeError(w, r, errNotFound("entry"))
		return
	}
	marks, err := a.store.Bookmarks(r.Context(), entryID)
	if err != nil {
		a.writeInternal(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, renderBookmarkList(marks))
}
