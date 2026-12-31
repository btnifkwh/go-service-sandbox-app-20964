package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestWorkspaceContract is the direct test suite entrypoint for the
// compose verify service. It judges the mounted workspace exactly as
// staged: the shipped baseline fails, a correct repair passes, and
// an independent model diff is graded on the same checks. With
// REQUIRE_LIVE_INFRA=1 the contract suites run in a workspace
// process reset against the real Postgres and Redis containers,
// then live probes exercise the separate api service over
// API_BASE_URL and prove real cache hits and Postgres persistence
// across processes, so a pure in memory implementation fails.
func TestWorkspaceContract(t *testing.T) {
	workspace, err := filepath.Abs(filepath.Join("..", "workspace"))
	if err != nil {
		t.Fatal(err)
	}
	live := os.Getenv("REQUIRE_LIVE_INFRA") == "1"
	var extraEnv []string
	if live {
		for _, name := range []string{"DATABASE_URL", "REDIS_URL",
			"API_BASE_URL"} {
			if os.Getenv(name) == "" {
				t.Fatalf("live check needs %s", name)
			}
		}
		extraEnv = append(extraEnv,
			"DATABASE_URL="+os.Getenv("DATABASE_URL"),
			"REDIS_URL="+os.Getenv("REDIS_URL"),
			"RESET_ON_START=1")
	}
	if code := runVerifier(workspace, "", "live", extraEnv); code != 0 {
		t.Fatalf("workspace contract suites exited %d", code)
	}
	if live {
		liveProbes(t, workspace)
	}
}

func apiJSON(t *testing.T, method, path string, body any) (int, map[string]any) {
	t.Helper()
	base := strings.TrimRight(os.Getenv("API_BASE_URL"), "/")
	var reader *strings.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = strings.NewReader(string(raw))
	} else {
		reader = strings.NewReader("")
	}
	req, err := http.NewRequest(method, base+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("X-Client-Class", "desktop")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("live api %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	decoded := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&decoded)
	return resp.StatusCode, decoded
}

func liveProbes(t *testing.T, workspace string) {
	t.Helper()
	status, ready := apiJSON(t, http.MethodGet, "/readyz", nil)
	if status != 200 || ready["store"] != "postgres" ||
		ready["cache"] != "redis" {
		t.Fatalf("live readyz status=%d store=%v cache=%v",
			status, ready["store"], ready["cache"])
	}
	t.Logf("live readyz store=postgres cache=redis entries=%v",
		ready["entries"])

	for i := 0; i < 2; i++ {
		status, _ = apiJSON(t, http.MethodGet, "/v1/entries/e-0007", nil)
		if status != 200 {
			t.Fatalf("live detail status=%d", status)
		}
	}
	base := strings.TrimRight(os.Getenv("API_BASE_URL"), "/")
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Get(base + "/metrics")
	if err != nil {
		t.Fatalf("live metrics: %v", err)
	}
	raw := make([]byte, 0, 8192)
	buf := make([]byte, 4096)
	for {
		n, readErr := resp.Body.Read(buf)
		raw = append(raw, buf[:n]...)
		if readErr != nil {
			break
		}
	}
	resp.Body.Close()
	hits := int64(-1)
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "entries_cache_detail_hits ") {
			hits, _ = strconv.ParseInt(
				strings.TrimSpace(strings.TrimPrefix(
					line, "entries_cache_detail_hits ")), 10, 64)
		}
	}
	if hits <= 0 {
		t.Fatalf("live redis cache detail hits=%d, want > 0", hits)
	}
	t.Logf("live redis cache detail hits=%d", hits)

	title := fmt.Sprintf("Live Persistence Probe %d", time.Now().UnixNano())
	status, created := apiJSON(t, http.MethodPost, "/v1/entries",
		map[string]any{"title": title, "region": "old-town"})
	createdID, _ := created["id"].(string)
	if status != 201 || createdID == "" {
		t.Fatalf("live create status=%d body=%v", status, created)
	}

	// A fresh workspace process without RESET_ON_START, sharing the
	// same Postgres and Redis, must see the api-created record. A
	// pure in memory store cannot pass this.
	bin, err := buildWorkspace(workspace)
	if err != nil {
		t.Fatalf("live persistence build: %v", err)
	}
	defer func() { _ = os.RemoveAll(filepath.Dir(bin)) }()
	h := &harness{bin: bin, client: &http.Client{Timeout: 10 * time.Second},
		extraEnv: []string{
			"DATABASE_URL=" + os.Getenv("DATABASE_URL"),
			"REDIS_URL=" + os.Getenv("REDIS_URL"),
		}}
	if err := h.start(); err != nil {
		t.Fatalf("live persistence process start: %v", err)
	}
	defer h.stop()
	status, _, fetched, _ := h.do(http.MethodGet,
		"/v1/entries/"+createdID, desktop(), nil)
	if status != 200 || strField(fetched, "title") != title {
		t.Fatalf("live persistence status=%d title=%v want %q",
			status, fetched["title"], title)
	}
	t.Logf("live postgres persistence across processes id=%s", createdID)
}
