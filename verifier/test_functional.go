package main

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Functional suite: the cross client contract itself, exercised the
// way the four client generations exercise it in production.

func runFunctional(h *harness) {
	suite := "functional"

	status, _, body, _ := h.do(http.MethodGet, "/healthz", nil, nil)
	h.record(suite, "health_ok",
		status == 200 && strField(body, "status") == "ok" && numField(body, "entries") == 240,
		fmt.Sprintf("status=%d entries=%v", status, body["entries"]))

	status, _, body, _ = h.do(http.MethodGet, "/v1/entries", desktop(), nil)
	items := itemsOf(body)
	_, hasCursor := body["next_cursor"].(string)
	h.record(suite, "desktop_default_page",
		status == 200 && len(items) == 20 && hasCursor && strField(items[0], "id") == "e-0001",
		fmt.Sprintf("status=%d items=%d first=%s cursor=%v", status, len(items), strField(items[0], "id"), hasCursor))

	// Full sweep at page size 20: 240 records, each exactly once, in
	// canonical order.
	seen := map[string]int{}
	order := []string{}
	cursor := ""
	pages := 0
	for {
		path := "/v1/entries?limit=20"
		if cursor != "" {
			path += "&cursor=" + cursor
		}
		_, _, page, _ := h.do(http.MethodGet, path, desktop(), nil)
		pages++
		for _, item := range itemsOf(page) {
			id := strField(item, "id")
			seen[id]++
			order = append(order, id)
		}
		next, ok := page["next_cursor"].(string)
		if !ok || next == "" || pages > 30 {
			break
		}
		cursor = next
	}
	unique := len(seen) == 240
	for _, n := range seen {
		if n != 1 {
			unique = false
		}
	}
	ordered := len(order) == 240 && order[0] == "e-0001" && order[239] == "e-0240"
	h.record(suite, "pagination_sweep_unique_240",
		unique && ordered && pages == 12,
		fmt.Sprintf("pages=%d unique_ids=%d first=%s last=%s", pages, len(seen), order[0], order[len(order)-1]))

	// Insert stability runs on its own sweep below in the regression
	// spirit but belongs to the contract: page one, insert, then the
	// remaining pages still deliver the original set exactly once.
	_, _, first, _ := h.do(http.MethodGet, "/v1/entries?limit=20", desktop(), nil)
	firstCursor, _ := first["next_cursor"].(string)
	originals := map[string]int{}
	for _, item := range itemsOf(first) {
		originals[strField(item, "id")]++
	}
	createStatus, _, created, _ := h.do(http.MethodPost, "/v1/entries", desktop(),
		map[string]any{"title": "Inserted Mid Paging", "region": "old-town"})
	cursor = firstCursor
	guard := 0
	for cursor != "" && guard < 30 {
		guard++
		_, _, page, _ := h.do(http.MethodGet, "/v1/entries?limit=20&cursor="+cursor, desktop(), nil)
		for _, item := range itemsOf(page) {
			originals[strField(item, "id")]++
		}
		next, _ := page["next_cursor"].(string)
		cursor = next
	}
	stable := createStatus == 201
	originalCount := 0
	for seq := 1; seq <= 240; seq++ {
		id := fmt.Sprintf("e-%04d", seq)
		if originals[id] == 1 {
			originalCount++
		} else {
			stable = false
		}
	}
	duplicates := 0
	for _, n := range originals {
		if n > 1 {
			duplicates++
		}
	}
	h.record(suite, "pagination_insert_stability",
		stable && duplicates == 0,
		fmt.Sprintf("created=%s originals_once=%d duplicated_ids=%d", strField(created, "id"), originalCount, duplicates))

	// Timestamps: UTC, RFC 3339, Z suffix, second precision.
	_, _, page, _ := h.do(http.MethodGet, "/v1/entries?limit=20", desktop(), nil)
	stampsOK := true
	sample := ""
	for _, item := range itemsOf(page) {
		ts := strField(item, "updated_at")
		if sample == "" {
			sample = ts
		}
		if !strings.HasSuffix(ts, "Z") || strings.Contains(ts, ".") {
			stampsOK = false
			continue
		}
		if _, err := time.Parse("2006-01-02T15:04:05Z", ts); err != nil {
			stampsOK = false
		}
	}
	h.record(suite, "timestamps_utc_rfc3339", stampsOK,
		fmt.Sprintf("sample=%s", sample))

	// Image negotiation across the ladder.
	negotiation := []struct {
		requested int
		want      float64
	}{{300, 320}, {480, 480}, {481, 640}, {2000, 1600}}
	negOK := true
	negDetail := []string{}
	for _, tc := range negotiation {
		_, _, detail, _ := h.do(http.MethodGet, fmt.Sprintf("/v1/entries/e-0007?img_w=%d", tc.requested), desktop(), nil)
		image, _ := detail["image"].(map[string]any)
		got := numField(image, "width")
		negDetail = append(negDetail, fmt.Sprintf("%d->%v", tc.requested, got))
		if got != tc.want || !strings.HasSuffix(strField(image, "url"), fmt.Sprintf("/%v.jpg", int(tc.want))) {
			negOK = false
		}
	}
	h.record(suite, "image_negotiation_widths", negOK, strings.Join(negDetail, " "))

	// Per class image defaults: desktop 1280, mobile 480, native
	// requests 800 and negotiates up to the 960 rendition.
	defaultsOK := true
	defaultDetail := []string{}
	for _, tc := range []struct {
		name    string
		headers map[string]string
		want    float64
	}{
		{"desktop", desktop(), 1280},
		{"mobile", mobile(), 480},
		{"native", native(), 960},
	} {
		_, _, detail, _ := h.do(http.MethodGet, "/v1/entries/e-0007", tc.headers, nil)
		image, _ := detail["image"].(map[string]any)
		got := numField(image, "width")
		defaultDetail = append(defaultDetail, fmt.Sprintf("%s=%v", tc.name, got))
		if got != tc.want {
			defaultsOK = false
		}
	}
	h.record(suite, "image_defaults_by_client", defaultsOK, strings.Join(defaultDetail, " "))

	_, _, mobilePage, _ := h.do(http.MethodGet, "/v1/entries", mobile(), nil)
	h.record(suite, "mobile_default_page_size",
		len(itemsOf(mobilePage)) == 10,
		fmt.Sprintf("items=%d", len(itemsOf(mobilePage))))

	status, _, unknownPage, _ := h.do(http.MethodGet, "/v1/entries",
		map[string]string{"X-Client-Class": "smart-tv"}, nil)
	unknownItems := itemsOf(unknownPage)
	unknownImage := map[string]any{}
	if len(unknownItems) > 0 {
		unknownImage, _ = unknownItems[0]["image"].(map[string]any)
	}
	h.record(suite, "unknown_client_defaults_mobile",
		status == 200 && len(unknownItems) == 10 && numField(unknownImage, "width") == 480,
		fmt.Sprintf("status=%d items=%d image_width=%v", status, len(unknownItems), unknownImage["width"]))

	// Idempotent replay: three identical writes, one bookmark.
	key := map[string]string{"X-Client-Class": "mobile", "Idempotency-Key": "verify-replay-1"}
	payload := map[string]any{"user_ref": "reader-7", "note": "save for saturday"}
	s1, _, b1, _ := h.do(http.MethodPost, "/v1/entries/e-0010/bookmarks", key, payload)
	s2, h2, b2, _ := h.do(http.MethodPost, "/v1/entries/e-0010/bookmarks", key, payload)
	s3, _, b3, _ := h.do(http.MethodPost, "/v1/entries/e-0010/bookmarks", key, payload)
	_, _, marks, _ := h.do(http.MethodGet, "/v1/entries/e-0010/bookmarks", mobile(), nil)
	h.record(suite, "idempotent_replay_same_bookmark",
		s1 == 201 && s2 == 200 && s3 == 200 &&
			strField(b1, "bookmark_id") != "" &&
			strField(b1, "bookmark_id") == strField(b2, "bookmark_id") &&
			strField(b1, "bookmark_id") == strField(b3, "bookmark_id") &&
			b2["replayed"] == true && h2.Get("Idempotency-Replayed") == "true" &&
			numField(marks, "count") == 1,
		fmt.Sprintf("statuses=%d/%d/%d bookmark=%s stored=%v", s1, s2, s3, strField(b1, "bookmark_id"), marks["count"]))

	// Same key, different body: conflict, and nothing new stored.
	s4, _, conflict, _ := h.do(http.MethodPost, "/v1/entries/e-0010/bookmarks", key,
		map[string]any{"user_ref": "reader-7", "note": "a different note"})
	_, _, marks, _ = h.do(http.MethodGet, "/v1/entries/e-0010/bookmarks", mobile(), nil)
	h.record(suite, "idempotency_conflict_409",
		s4 == 409 && errorCode(conflict) == "idempotency_conflict" && numField(marks, "count") == 1,
		fmt.Sprintf("status=%d code=%s stored=%v", s4, errorCode(conflict), marks["count"]))

	// Legacy v1 shape: name/ts/img present, v2 fields absent.
	_, _, legacyPage, _ := h.do(http.MethodGet, "/v1/entries?limit=3", legacy(), nil)
	legacyItems := itemsOf(legacyPage)
	legacyOK := len(legacyItems) == 3
	if legacyOK {
		first := legacyItems[0]
		_, hasTitle := first["title"]
		_, hasUpdated := first["updated_at"]
		_, hasImage := first["image"]
		legacyOK = strField(first, "name") != "" && numField(first, "ts") > 0 &&
			strings.HasSuffix(strField(first, "img"), ".jpg") &&
			!hasTitle && !hasUpdated && !hasImage
	}
	h.record(suite, "legacy_v1_fields", legacyOK,
		fmt.Sprintf("items=%d first_keys_checked=true", len(legacyItems)))

	// Legacy aliases: page_size and img mean limit and img_w.
	_, _, aliasPage, _ := h.do(http.MethodGet, "/v1/entries?page_size=5&img=300", legacy(), nil)
	aliasItems := itemsOf(aliasPage)
	aliasOK := len(aliasItems) == 5
	if aliasOK {
		aliasOK = strings.HasSuffix(strField(aliasItems[0], "img"), "/320.jpg")
	}
	h.record(suite, "legacy_aliases", aliasOK,
		fmt.Sprintf("items=%d alias_img_320=%v", len(aliasItems), aliasOK))

	// Error envelope and trace echo on a bad cursor.
	status, respHeader, errBody, _ := h.do(http.MethodGet, "/v1/entries?cursor=not-a-cursor!!",
		map[string]string{"X-Client-Class": "desktop", "X-Trace-Id": "verify-trace-42"}, nil)
	errObj, _ := errBody["error"].(map[string]any)
	h.record(suite, "error_envelope_bad_cursor",
		status == 400 && errorCode(errBody) == "invalid_cursor" &&
			strField(errObj, "trace_id") == "verify-trace-42" &&
			respHeader.Get("X-Trace-Id") == "verify-trace-42",
		fmt.Sprintf("status=%d code=%s trace_echoed=%v", status, errorCode(errBody), respHeader.Get("X-Trace-Id") == "verify-trace-42"))

	// Trace header on success, generated when absent.
	_, respHeader, _, _ = h.do(http.MethodGet, "/v1/entries/e-0001", desktop(), nil)
	h.record(suite, "trace_id_on_success",
		respHeader.Get("X-Trace-Id") != "",
		fmt.Sprintf("trace_present=%v", respHeader.Get("X-Trace-Id") != ""))

	status, _, errBody, _ = h.do(http.MethodGet, "/v1/entries/e-9999", desktop(), nil)
	h.record(suite, "not_found_envelope",
		status == 404 && errorCode(errBody) == "not_found",
		fmt.Sprintf("status=%d code=%s", status, errorCode(errBody)))

	// ETag revalidation, and legacy rendering carries a different tag.
	_, detailHeader, _, _ := h.do(http.MethodGet, "/v1/entries/e-0003", native(), nil)
	etag := detailHeader.Get("ETag")
	revalStatus, _, _, revalRaw := h.do(http.MethodGet, "/v1/entries/e-0003",
		map[string]string{"X-Client-Class": "native", "If-None-Match": etag}, nil)
	_, legacyHeader, _, _ := h.do(http.MethodGet, "/v1/entries/e-0003", legacy(), nil)
	h.record(suite, "detail_etag_revalidation",
		etag != "" && revalStatus == 304 && len(revalRaw) == 0 &&
			legacyHeader.Get("ETag") != "" && legacyHeader.Get("ETag") != etag,
		fmt.Sprintf("etag_present=%v revalidate_status=%d legacy_tag_differs=%v",
			etag != "", revalStatus, legacyHeader.Get("ETag") != etag))

	// Create roundtrip: the inserted record sorts first and reads back.
	createStatus, _, created, _ = h.do(http.MethodPost, "/v1/entries", desktop(),
		map[string]any{"title": "Roundtrip Lookout", "region": "riverbend"})
	createdID := strField(created, "id")
	_, _, readBack, _ := h.do(http.MethodGet, "/v1/entries/"+createdID, desktop(), nil)
	_, _, topPage, _ := h.do(http.MethodGet, "/v1/entries?limit=1", desktop(), nil)
	topItems := itemsOf(topPage)
	h.record(suite, "create_entry_roundtrip",
		createStatus == 201 && createdID != "" &&
			strField(readBack, "title") == "Roundtrip Lookout" &&
			len(topItems) == 1 && strField(topItems[0], "id") == createdID,
		fmt.Sprintf("status=%d id=%s sorts_first=%v", createStatus, createdID,
			len(topItems) == 1 && strField(topItems[0], "id") == createdID))
}
