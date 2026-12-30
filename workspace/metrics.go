package main

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// metricsRegistry holds in process request counters and latency
// buckets. It is intentionally small: the deployment scrapes the
// text endpoint and aggregates across replicas downstream.
type metricsRegistry struct {
	mu       sync.Mutex
	requests map[string]int64
	statuses map[int]int64
	buckets  []int64
	totalMs  float64
	observed int64
}

// latencyBoundsMs are the histogram bucket edges in milliseconds.
var latencyBoundsMs = []float64{1, 5, 10, 25, 50, 100, 150, 300, 1000}

func newMetricsRegistry() *metricsRegistry {
	return &metricsRegistry{
		requests: map[string]int64{},
		statuses: map[int]int64{},
		buckets:  make([]int64, len(latencyBoundsMs)+1),
	}
}

// observe records one finished request.
func (m *metricsRegistry) observe(route string, status int, elapsed time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests[route]++
	m.statuses[status]++
	ms := float64(elapsed.Microseconds()) / 1000.0
	m.totalMs += ms
	m.observed++
	placed := false
	for i, bound := range latencyBoundsMs {
		if ms <= bound {
			m.buckets[i]++
			placed = true
			break
		}
	}
	if !placed {
		m.buckets[len(m.buckets)-1]++
	}
}

// snapshot copies the registry for rendering without holding the
// lock during string building.
func (m *metricsRegistry) snapshot() (map[string]int64, map[int]int64, []int64, float64, int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	requests := make(map[string]int64, len(m.requests))
	for k, v := range m.requests {
		requests[k] = v
	}
	statuses := make(map[int]int64, len(m.statuses))
	for k, v := range m.statuses {
		statuses[k] = v
	}
	buckets := append([]int64(nil), m.buckets...)
	return requests, statuses, buckets, m.totalMs, m.observed
}

// renderText produces the Prometheus style exposition. Series are
// sorted so two scrapes of an idle process are byte identical.
func (m *metricsRegistry) renderText(extra map[string]int64) string {
	requests, statuses, buckets, totalMs, observed := m.snapshot()
	var b strings.Builder
	b.WriteString("# entries service metrics\n")
	routes := make([]string, 0, len(requests))
	for route := range requests {
		routes = append(routes, route)
	}
	sort.Strings(routes)
	for _, route := range routes {
		fmt.Fprintf(&b, "entries_requests_total{route=%q} %d\n", route, requests[route])
	}
	codes := make([]int, 0, len(statuses))
	for code := range statuses {
		codes = append(codes, code)
	}
	sort.Ints(codes)
	for _, code := range codes {
		fmt.Fprintf(&b, "entries_responses_total{status=\"%d\"} %d\n", code, statuses[code])
	}
	var cumulative int64
	for i, bound := range latencyBoundsMs {
		cumulative += buckets[i]
		fmt.Fprintf(&b, "entries_request_latency_ms_bucket{le=\"%g\"} %d\n", bound, cumulative)
	}
	cumulative += buckets[len(buckets)-1]
	fmt.Fprintf(&b, "entries_request_latency_ms_bucket{le=\"+Inf\"} %d\n", cumulative)
	fmt.Fprintf(&b, "entries_request_latency_ms_sum %.3f\n", totalMs)
	fmt.Fprintf(&b, "entries_request_latency_ms_count %d\n", observed)
	names := make([]string, 0, len(extra))
	for name := range extra {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		fmt.Fprintf(&b, "entries_%s %d\n", name, extra[name])
	}
	return b.String()
}

// metricsHandler serves the registry plus live store and cache
// gauges gathered at scrape time.
func (a *app) metricsHandler(w http.ResponseWriter, r *http.Request) {
	extra := map[string]int64{}
	if count, err := a.store.Count(r.Context()); err == nil {
		extra["catalog_entries"] = int64(count)
	}
	if total, ok := a.bookmarkTotal(r.Context()); ok {
		extra["bookmarks_total"] = int64(total)
	}
	if a.cache.enabled() {
		extra["cache_bookmark_writes"] = a.cache.Counter(r.Context(), "bookmark_writes")
		extra["cache_detail_hits"] = a.cache.Counter(r.Context(), "detail_hits")
		extra["cache_detail_misses"] = a.cache.Counter(r.Context(), "detail_misses")
	}
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(a.metrics.renderText(extra)))
}
