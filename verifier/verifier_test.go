package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestWorkspaceContract is the direct test suite entrypoint for the
// compose verify service. It judges the mounted workspace exactly as
// staged: the shipped baseline fails, a correct repair passes, and
// an independent model diff is graded on the same checks. With
// REQUIRE_LIVE_INFRA=1 the workspace under test runs against the
// real Postgres and Redis containers named by DATABASE_URL and
// REDIS_URL, reset on start.
func TestWorkspaceContract(t *testing.T) {
	workspace, err := filepath.Abs(filepath.Join("..", "workspace"))
	if err != nil {
		t.Fatal(err)
	}
	var extraEnv []string
	if os.Getenv("REQUIRE_LIVE_INFRA") == "1" {
		for _, name := range []string{"DATABASE_URL", "REDIS_URL"} {
			value := os.Getenv(name)
			if value == "" {
				t.Fatalf("live check needs %s", name)
			}
			extraEnv = append(extraEnv, name+"="+value)
		}
		extraEnv = append(extraEnv, "RESET_ON_START=1")
	}
	if code := runVerifier(workspace, "", "live", extraEnv); code != 0 {
		t.Fatalf("workspace contract suites exited %d", code)
	}
}
