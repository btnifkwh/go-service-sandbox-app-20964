package main

import (
	"encoding/json"
	"fmt"
	"net/http"
)

// Error codes the API contract names. Handlers reference these
// constants so the wire values stay spelled one way everywhere.
const (
	codeInvalidCursor    = "invalid_cursor"
	codeInvalidLimit     = "invalid_limit"
	codeInvalidImageW    = "invalid_image_width"
	codeMissingIdemKey   = "missing_idempotency_key"
	codeValidationFailed = "validation_failed"
	codeIdempotencyClash = "idempotency_conflict"
	codeNotFound         = "not_found"
	codeMethodNotAllowed = "method_not_allowed"
	codeInternal         = "internal_error"
)

// apiError pairs an HTTP status with a stable machine readable code
// and a human readable message.
type apiError struct {
	Status  int
	Code    string
	Message string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message)
}

func newAPIError(status int, code, message string) *apiError {
	return &apiError{Status: status, Code: code, Message: message}
}

func errNotFound(what string) *apiError {
	return newAPIError(http.StatusNotFound, codeNotFound, what+" not found")
}

func errValidation(message string) *apiError {
	return newAPIError(http.StatusBadRequest, codeValidationFailed, message)
}

// writeJSON serializes one payload with the JSON content type every
// successful response carries.
func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

// writeRawJSON sends pre rendered bytes, used by the cached detail
// path so cache hits skip re encoding.
func writeRawJSON(w http.ResponseWriter, status int, raw []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
	if len(raw) == 0 || raw[len(raw)-1] != '\n' {
		_, _ = w.Write([]byte("\n"))
	}
}

// writeError sends one failure response for the request. The trace
// identifier travels with the request context for log correlation.
func writeError(w http.ResponseWriter, r *http.Request, err *apiError) {
	_ = traceIDFrom(r.Context())
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(err.Status)
	fmt.Fprintln(w, err.Message)
}

// writeInternal logs the underlying failure server side and answers
// with the generic internal shape so internals never leak.
func (a *app) writeInternal(w http.ResponseWriter, r *http.Request, err error) {
	a.logf("internal error trace=%s path=%s err=%v",
		traceIDFrom(r.Context()), r.URL.Path, err)
	writeError(w, r, newAPIError(http.StatusInternalServerError,
		codeInternal, "internal error"))
}
