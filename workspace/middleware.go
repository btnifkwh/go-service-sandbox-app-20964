package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"time"
)

type contextKey string

const traceContextKey contextKey = "trace-id"

// traceIDFrom returns the trace identifier bound to a request, or
// an empty string when the middleware has not run.
func traceIDFrom(ctx context.Context) string {
	if value, ok := ctx.Value(traceContextKey).(string); ok {
		return value
	}
	return ""
}

// newTraceID mints a random trace identifier for requests that
// arrive without one.
func newTraceID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("trace-%d", time.Now().UnixNano())
	}
	return "trace-" + hex.EncodeToString(buf)
}

// statusRecorder captures the response status for access logs and
// metrics while passing everything else through untouched.
type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (s *statusRecorder) WriteHeader(status int) {
	s.status = status
	s.ResponseWriter.WriteHeader(status)
}

func (s *statusRecorder) Write(p []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(p)
	s.bytes += n
	return n, err
}

// traceMiddleware binds a trace identifier to each request for log
// correlation across the handler chain.
func (a *app) traceMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		traceID := strings.TrimSpace(r.Header.Get(headerTraceID))
		if traceID == "" {
			traceID = newTraceID()
		}
		ctx := context.WithValue(r.Context(), traceContextKey, traceID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// accessMiddleware records one structured line per request and
// feeds the metrics registry with route, status and latency.
func (a *app) accessMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		recorder := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(recorder, r)
		elapsed := time.Since(start)
		route := routeLabel(r)
		a.metrics.observe(route, recorder.status, elapsed)
		a.logf("request method=%s path=%s status=%d bytes=%d latency_ms=%.2f trace=%s",
			r.Method, r.URL.Path, recorder.status, recorder.bytes,
			float64(elapsed.Microseconds())/1000.0, traceIDFrom(r.Context()))
	})
}

// recoveryMiddleware turns a handler panic into the internal error
// shape instead of a dropped connection.
func (a *app) recoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				a.logf("panic recovered path=%s value=%v", r.URL.Path, recovered)
				writeError(w, r, newAPIError(http.StatusInternalServerError,
					codeInternal, "internal error"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// routeLabel collapses concrete paths into stable metric labels so
// per record identifiers do not explode series cardinality.
func routeLabel(r *http.Request) string {
	path := r.URL.Path
	switch {
	case path == "/healthz":
		return "healthz"
	case path == "/readyz":
		return "readyz"
	case path == "/metrics":
		return "metrics"
	case path == "/v1/entries":
		return "entries"
	case strings.HasSuffix(path, "/bookmarks"):
		return "bookmarks"
	case strings.HasPrefix(path, "/v1/entries/"):
		return "entry_detail"
	default:
		return "other"
	}
}

// chain applies middleware in the order the service relies on:
// recovery outermost, then tracing, then access recording.
func (a *app) chain(handler http.Handler) http.Handler {
	return a.recoveryMiddleware(a.traceMiddleware(a.accessMiddleware(handler)))
}
