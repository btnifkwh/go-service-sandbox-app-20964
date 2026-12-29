package main

import (
	"fmt"
	"net/http"
	"sort"
	"time"
)

// Interaction suite: whole client journeys across several requests,
// plus the latency budget under mixed client traffic.

func runInteraction(h *harness) {
	suite := "interaction"

	// Desktop journey: browse, open, save, confirm the save.
	_, _, page, _ := h.do(http.MethodGet, "/v1/entries", desktop(), nil)
	first := itemsOf(page)[0]
	detailStatus, _, detail, _ := h.do(http.MethodGet, "/v1/entries/"+strField(first, "id"), desktop(), nil)
	saveStatus, _, saved, _ := h.do(http.MethodPost, "/v1/entries/"+strField(first, "id")+"/bookmarks",
		map[string]string{"X-Client-Class": "desktop", "Idempotency-Key": "verify-desktop-flow"},
		map[string]any{"user_ref": "reader-desktop", "note": "weekend shortlist"})
	_, _, marks, _ := h.do(http.MethodGet, "/v1/entries/"+strField(first, "id")+"/bookmarks", desktop(), nil)
	h.record(suite, "desktop_flow",
		detailStatus == 200 && strField(detail, "id") == strField(first, "id") &&
			saveStatus == 201 && strField(saved, "bookmark_id") != "" &&
			numField(marks, "count") == 1,
		fmt.Sprintf("detail=%d save=%d stored=%v", detailStatus, saveStatus, marks["count"]))

	// Mobile journey: small pages, small images, then the next page
	// continues where the first stopped.
	_, _, mobileFirst, _ := h.do(http.MethodGet, "/v1/entries", mobile(), nil)
	mobileItems := itemsOf(mobileFirst)
	mobileImage, _ := mobileItems[0]["image"].(map[string]any)
	nextCursor, _ := mobileFirst["next_cursor"].(string)
	_, _, mobileSecond, _ := h.do(http.MethodGet, "/v1/entries?cursor="+nextCursor, mobile(), nil)
	secondItems := itemsOf(mobileSecond)
	overlap := false
	seenFirst := map[string]bool{}
	for _, item := range mobileItems {
		seenFirst[strField(item, "id")] = true
	}
	for _, item := range secondItems {
		if seenFirst[strField(item, "id")] {
			overlap = true
		}
	}
	h.record(suite, "mobile_flow_defaults",
		len(mobileItems) == 10 && numField(mobileImage, "width") == 480 &&
			len(secondItems) == 10 && !overlap,
		fmt.Sprintf("page1=%d image_width=%v page2=%d overlap=%v",
			len(mobileItems), mobileImage["width"], len(secondItems), overlap))

	// Native journey: revalidate a cached detail, then save with a
	// retry the way the app does on a flaky connection.
	_, nativeHeader, _, _ := h.do(http.MethodGet, "/v1/entries/e-0042", native(), nil)
	etag := nativeHeader.Get("ETag")
	revalStatus, _, _, _ := h.do(http.MethodGet, "/v1/entries/e-0042",
		map[string]string{"X-Client-Class": "native", "If-None-Match": etag}, nil)
	nativeKey := map[string]string{"X-Client-Class": "native", "Idempotency-Key": "verify-native-flow"}
	n1, _, nb1, _ := h.do(http.MethodPost, "/v1/entries/e-0042/bookmarks", nativeKey,
		map[string]any{"user_ref": "reader-native", "note": "offline queue"})
	n2, _, nb2, _ := h.do(http.MethodPost, "/v1/entries/e-0042/bookmarks", nativeKey,
		map[string]any{"user_ref": "reader-native", "note": "offline queue"})
	h.record(suite, "native_etag_and_retry_flow",
		etag != "" && revalStatus == 304 && n1 == 201 && n2 == 200 &&
			strField(nb1, "bookmark_id") == strField(nb2, "bookmark_id"),
		fmt.Sprintf("revalidate=%d saves=%d/%d same_bookmark=%v",
			revalStatus, n1, n2, strField(nb1, "bookmark_id") == strField(nb2, "bookmark_id")))

	// Weak network sequence: the same write retried four times after
	// apparent timeouts still stores exactly one bookmark.
	weakKey := map[string]string{"X-Client-Class": "mobile", "Idempotency-Key": "verify-weak-network"}
	weakIDs := map[string]bool{}
	for attempt := 0; attempt < 5; attempt++ {
		_, _, b, _ := h.do(http.MethodPost, "/v1/entries/e-0060/bookmarks", weakKey,
			map[string]any{"user_ref": "reader-weak", "note": "tunnel retry"})
		weakIDs[strField(b, "bookmark_id")] = true
	}
	_, _, weakMarks, _ := h.do(http.MethodGet, "/v1/entries/e-0060/bookmarks", mobile(), nil)
	h.record(suite, "weak_network_retry_sequence",
		len(weakIDs) == 1 && numField(weakMarks, "count") == 1,
		fmt.Sprintf("attempts=5 distinct_bookmarks=%d stored=%v", len(weakIDs), weakMarks["count"]))

	// Every client class sees the same canonical order; only page
	// size, image width and field generation differ.
	firstIDs := map[string]string{}
	for name, headers := range map[string]map[string]string{
		"desktop": desktop(), "mobile": mobile(), "native": native(), "legacy": legacy(),
	} {
		_, _, p, _ := h.do(http.MethodGet, "/v1/entries?limit=5", headers, nil)
		firstIDs[name] = strField(itemsOf(p)[0], "id")
	}
	sameOrder := firstIDs["desktop"] == "e-0001" &&
		firstIDs["mobile"] == firstIDs["desktop"] &&
		firstIDs["native"] == firstIDs["desktop"] &&
		firstIDs["legacy"] == firstIDs["desktop"]
	h.record(suite, "mixed_client_same_order", sameOrder,
		fmt.Sprintf("desktop=%s mobile=%s native=%s legacy=%s",
			firstIDs["desktop"], firstIDs["mobile"], firstIDs["native"], firstIDs["legacy"]))

	// Latency budget: 120 mixed list requests, p95 under 150 ms on
	// loopback. The measured value goes to stdout only; the report
	// detail stays deterministic so report hashes reproduce.
	classes := []map[string]string{desktop(), mobile(), native(), legacy()}
	latencies := make([]time.Duration, 0, 120)
	for i := 0; i < 120; i++ {
		start := time.Now()
		status, _, _, _ := h.do(http.MethodGet, "/v1/entries", classes[i%len(classes)], nil)
		latencies = append(latencies, time.Since(start))
		if status != 200 {
			break
		}
	}
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	p95 := latencies[int(float64(len(latencies))*0.95)-1]
	fmt.Printf("interaction p95 latency measured %s over %d requests\n", p95.Round(time.Microsecond), len(latencies))
	h.record(suite, "p95_latency_under_150ms",
		len(latencies) == 120 && p95 < 150*time.Millisecond,
		"requests=120 budget_ms=150")
}
