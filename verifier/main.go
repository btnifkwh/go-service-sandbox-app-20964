package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The verifier is behavior only. It builds the workspace under test,
// starts it on an ephemeral loopback port and speaks HTTP to it the
// way desktop, mobile, native and legacy clients would. It never
// reads the workspace source, so any implementation that honors the
// contract in instruction.md passes, whatever its internals.

type checkResult struct {
	Suite  string `json:"suite"`
	Name   string `json:"name"`
	Pass   bool   `json:"pass"`
	Detail string `json:"detail"`
}

type report struct {
	Label  string        `json:"label"`
	Total  int           `json:"total"`
	Passed int           `json:"passed"`
	Failed int           `json:"failed"`
	Checks []checkResult `json:"checks"`
}

type harness struct {
	extraEnv []string
	bin      string
	cmd      *exec.Cmd
	base     string
	client   *http.Client
	results  []checkResult
}

func (h *harness) record(suite, name string, pass bool, detail string) {
	h.results = append(h.results, checkResult{Suite: suite, Name: name, Pass: pass, Detail: detail})
	verdict := "PASS"
	if !pass {
		verdict = "FAIL"
	}
	fmt.Printf("%s %s/%s %s\n", verdict, suite, name, detail)
}

func (h *harness) start() error {
	cmd := exec.Command(h.bin)
	// The workspace under test starts from a known state: live
	// infrastructure variables from the surrounding environment are
	// scrubbed unless the caller passes them explicitly with -env,
	// which is how the compose live check points a variant at the
	// real database and cache containers.
	env := []string{}
	for _, kv := range os.Environ() {
		name := kv[:strings.Index(kv, "=")]
		switch name {
		case "DATABASE_URL", "REDIS_URL", "RESET_ON_START",
			"API_BASE_URL", "REQUIRE_LIVE_INFRA":
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = append(env, "HOST=127.0.0.1", "PORT=0")
	cmd.Env = append(cmd.Env, h.extraEnv...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	h.cmd = cmd
	line, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		return fmt.Errorf("reading listening line: %w", err)
	}
	addr := strings.TrimSpace(strings.TrimPrefix(line, "listening "))
	h.base = "http://" + addr
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		status, _, _, _ := h.do(http.MethodGet, "/healthz", nil, nil)
		if status == http.StatusOK {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("service did not become healthy at %s", h.base)
}

func (h *harness) stop() {
	if h.cmd != nil && h.cmd.Process != nil {
		_ = h.cmd.Process.Kill()
		_, _ = h.cmd.Process.Wait()
		h.cmd = nil
	}
}

func (h *harness) restart() error {
	h.stop()
	return h.start()
}

// do performs one HTTP request and decodes a JSON object body when
// present. A nil body sends no payload.
func (h *harness) do(method, path string, headers map[string]string, body any) (int, http.Header, map[string]any, []byte) {
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, h.base+path, reader)
	if err != nil {
		return 0, nil, nil, nil
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return 0, nil, nil, nil
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var decoded map[string]any
	_ = json.Unmarshal(raw, &decoded)
	return resp.StatusCode, resp.Header, decoded, raw
}

func itemsOf(body map[string]any) []map[string]any {
	raw, _ := body["items"].([]any)
	items := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if m, ok := item.(map[string]any); ok {
			items = append(items, m)
		}
	}
	return items
}

func strField(m map[string]any, key string) string {
	v, _ := m[key].(string)
	return v
}

func numField(m map[string]any, key string) float64 {
	v, _ := m[key].(float64)
	return v
}

func errorCode(body map[string]any) string {
	errObj, _ := body["error"].(map[string]any)
	return strField(errObj, "code")
}

func desktop() map[string]string { return map[string]string{"X-Client-Class": "desktop"} }
func mobile() map[string]string  { return map[string]string{"X-Client-Class": "mobile"} }
func native() map[string]string  { return map[string]string{"X-Client-Class": "native"} }
func legacy() map[string]string {
	return map[string]string{"X-Client-Class": "mobile", "X-Client-Version": "1.4.2"}
}

func buildWorkspace(workspace string) (string, error) {
	tmp, err := os.MkdirTemp("", "entries-verifier-")
	if err != nil {
		return "", err
	}
	bin := filepath.Join(tmp, "entriesd")
	cmd := exec.Command("go", "build", "-buildvcs=false", "-trimpath", "-o", bin, ".")
	cmd.Dir = workspace
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOPROXY=off", "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		_ = os.RemoveAll(tmp)
		return "", fmt.Errorf("go build in %s: %v\n%s", workspace, err, out)
	}
	return bin, nil
}

func main() {
	workspace := flag.String("workspace", "workspace", "workspace directory to build and exercise")
	reportPath := flag.String("report", "", "optional path for the deterministic JSON report")
	label := flag.String("label", "workspace", "label recorded in the report")
	var extraEnv multiFlag
	flag.Var(&extraEnv, "env", "extra KEY=VALUE environment for the workspace process, repeatable")
	flag.Parse()
	os.Exit(runVerifier(*workspace, *reportPath, *label, extraEnv))
}

// runVerifier builds the workspace exactly as staged and runs every
// contract suite against it. It returns 0 only when all checks pass,
// so the shipped baseline fails and a correct repair passes. The
// compose verify service reaches it through go test, and the offline
// audit reaches it through the verifier binary.
func runVerifier(workspace, reportPath, label string, extraEnv []string) int {
	abs, err := filepath.Abs(workspace)
	if err != nil {
		fmt.Println("FAIL verifier/workspace", err)
		return 1
	}
	bin, err := buildWorkspace(abs)
	if err != nil {
		fmt.Println("FAIL verifier/build", err)
		return 1
	}
	defer func() { _ = os.RemoveAll(filepath.Dir(bin)) }()
	h := &harness{bin: bin, extraEnv: extraEnv, client: &http.Client{Timeout: 10 * time.Second}}
	suites := []struct {
		name string
		run  func(*harness)
	}{
		{"functional", runFunctional},
		{"regression", runRegression},
		{"interaction", runInteraction},
	}
	for _, suite := range suites {
		if err := h.restart(); err != nil {
			fmt.Println("FAIL verifier/start", suite.name, err)
			h.stop()
			_ = os.RemoveAll(filepath.Dir(bin))
			return 1
		}
		suite.run(h)
	}
	h.stop()

	rep := report{Label: label, Checks: h.results}
	for _, r := range h.results {
		rep.Total++
		if r.Pass {
			rep.Passed++
		} else {
			rep.Failed++
		}
	}
	fmt.Printf("verifier label=%s passed=%d failed=%d total=%d\n", rep.Label, rep.Passed, rep.Failed, rep.Total)
	if reportPath != "" {
		raw, _ := json.MarshalIndent(rep, "", "  ")
		raw = append(raw, '\n')
		if err := os.WriteFile(reportPath, raw, 0o644); err != nil {
			fmt.Println("FAIL verifier/report", err)
			_ = os.RemoveAll(filepath.Dir(bin))
			return 1
		}
		fmt.Printf("report written to %s\n", reportPath)
	}
	_ = os.RemoveAll(filepath.Dir(bin))
	if rep.Failed > 0 {
		return 1
	}
	return 0
}

// multiFlag collects repeatable -env values.
type multiFlag []string

func (m *multiFlag) String() string { return strings.Join(*m, ",") }

func (m *multiFlag) Set(value string) error {
	if !strings.Contains(value, "=") {
		return fmt.Errorf("env value %q is not KEY=VALUE", value)
	}
	*m = append(*m, value)
	return nil
}
