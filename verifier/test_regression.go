package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
)

// Regression suite: boundary inputs and failure shapes that must not
// regress while the contract is repaired. Every case here returned
// something wrong, silent or plain text in the shipped build.

func runRegression(h *harness) {
	suite := "regression"

	_, _, page, _ := h.do(http.MethodGet, "/v1/entries?limit=999", desktop(), nil)
	h.record(suite, "limit_clamped_to_50",
		len(itemsOf(page)) == 50,
		fmt.Sprintf("items=%d", len(itemsOf(page))))

	clampOK := true
	detail := []string{}
	for _, raw := range []string{"0", "-3", "abc"} {
		status, _, body, _ := h.do(http.MethodGet, "/v1/entries?limit="+raw, desktop(), nil)
		detail = append(detail, fmt.Sprintf("limit=%s:%d/%s", raw, status, errorCode(body)))
		if status != 400 || errorCode(body) != "invalid_limit" {
			clampOK = false
		}
	}
	h.record(suite, "invalid_limit_400", clampOK, strings.Join(detail, " "))

	widthOK := true
	detail = []string{}
	for _, raw := range []string{"0", "-1", "wide"} {
		status, _, body, _ := h.do(http.MethodGet, "/v1/entries?img_w="+raw, mobile(), nil)
		detail = append(detail, fmt.Sprintf("img_w=%s:%d/%s", raw, status, errorCode(body)))
		if status != 400 || errorCode(body) != "invalid_image_width" {
			widthOK = false
		}
	}
	h.record(suite, "invalid_image_width_400", widthOK, strings.Join(detail, " "))

	status, _, body, _ := h.do(http.MethodPost, "/v1/entries/e-0005/bookmarks", mobile(),
		map[string]any{"user_ref": "reader-9", "note": "no key sent"})
	h.record(suite, "missing_idempotency_key_400",
		status == 400 && errorCode(body) == "missing_idempotency_key",
		fmt.Sprintf("status=%d code=%s", status, errorCode(body)))

	status, _, body, _ = h.do(http.MethodPost, "/v1/entries/e-9999/bookmarks",
		map[string]string{"X-Client-Class": "mobile", "Idempotency-Key": "verify-missing-entry"},
		map[string]any{"user_ref": "reader-9", "note": "nowhere to save"})
	h.record(suite, "bookmark_missing_entry_404",
		status == 404 && errorCode(body) == "not_found",
		fmt.Sprintf("status=%d code=%s", status, errorCode(body)))

	// Twelve concurrent retries of one key store one bookmark and
	// every caller learns the same bookmark id.
	const racers = 12
	ids := make([]string, racers)
	statuses := make([]int, racers)
	var wg sync.WaitGroup
	for i := 0; i < racers; i++ {
		wg.Add(1)
		go func(slot int) {
			defer wg.Done()
			s, _, b, _ := h.do(http.MethodPost, "/v1/entries/e-0020/bookmarks",
				map[string]string{"X-Client-Class": "native", "Idempotency-Key": "verify-race-1"},
				map[string]any{"user_ref": "reader-race", "note": "same tap, twelve times"})
			statuses[slot] = s
			ids[slot] = strField(b, "bookmark_id")
		}(i)
	}
	wg.Wait()
	_, _, marks, _ := h.do(http.MethodGet, "/v1/entries/e-0020/bookmarks", native(), nil)
	sameID := ids[0] != ""
	created := 0
	for i := 0; i < racers; i++ {
		if ids[i] != ids[0] {
			sameID = false
		}
		if statuses[i] == 201 {
			created++
		}
	}
	h.record(suite, "concurrent_same_key_single_bookmark",
		sameID && created == 1 && numField(marks, "count") == 1,
		fmt.Sprintf("racers=%d created_responses=%d stored=%v", racers, created, marks["count"]))

	status, _, body, _ = h.do(http.MethodDelete, "/v1/entries", desktop(), nil)
	h.record(suite, "method_not_allowed_envelope",
		status == 405 && errorCode(body) == "method_not_allowed",
		fmt.Sprintf("status=%d code=%s", status, errorCode(body)))

	_, respHeader, _, _ := h.do(http.MethodGet, "/v1/entries?limit=1", desktop(), nil)
	h.record(suite, "content_type_json",
		strings.HasPrefix(respHeader.Get("Content-Type"), "application/json"),
		fmt.Sprintf("content_type=%s", respHeader.Get("Content-Type")))

	// A cursor that decodes but was never issued is still a clean
	// 400, not a 500 and not a silent first page.
	status, _, body, _ = h.do(http.MethodGet, "/v1/entries?cursor=aGVsbG8td29ybGQ", desktop(), nil)
	h.record(suite, "cursor_tamper_400_not_500",
		status == 400 && errorCode(body) == "invalid_cursor",
		fmt.Sprintf("status=%d code=%s", status, errorCode(body)))

	status, _, body, _ = h.do(http.MethodPost, "/v1/entries/e-0005/bookmarks",
		map[string]string{"X-Client-Class": "mobile", "Idempotency-Key": "verify-no-user"},
		map[string]any{"note": "forgot who I am"})
	h.record(suite, "bookmark_validation_400",
		status == 400 && errorCode(body) == "validation_failed",
		fmt.Sprintf("status=%d code=%s", status, errorCode(body)))

	status, _, body, _ = h.do(http.MethodPost, "/v1/entries", desktop(),
		map[string]any{"region": "old-town"})
	h.record(suite, "create_entry_validation_400",
		status == 400 && errorCode(body) == "validation_failed",
		fmt.Sprintf("status=%d code=%s", status, errorCode(body)))

	status, _, body, _ = h.do(http.MethodGet, "/v1/unknown-route", desktop(), nil)
	h.record(suite, "unknown_route_404_envelope",
		status == 404 && errorCode(body) == "not_found",
		fmt.Sprintf("status=%d code=%s", status, errorCode(body)))
}
