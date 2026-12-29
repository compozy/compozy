//go:build integration && release_score && !windows

package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/backgroundmodel"
	"github.com/compozy/compozy/internal/testutil/triagescore"
)

// The release lab supplies a stopped, isolated home with active instances.
// TestMain replaces COMPOZY_HOME. Never fall back to the operator's default home.
func liveScoreRunner(t *testing.T) backgroundmodel.Runner {
	t.Helper()
	home := os.Getenv("COMPOZY_SCORE_HOME")
	if !filepath.IsAbs(home) {
		t.Fatal("Set COMPOZY_SCORE_HOME to the absolute path of the isolated release home.")
	}
	t.Setenv("COMPOZY_HOME", home)
	d, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(d.homePaths.DatabaseFile); err != nil {
		t.Fatal("The release home requires a prepared instance database.")
	}
	if err := d.boot(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := d.shutdownWithOperation(context.Background(), true); err != nil {
			t.Error(err)
		}
	})
	worker := d.runtimeWorkers.memoryUpkeep
	if worker == nil || worker.runner == nil {
		t.Fatal("The daemon did not initialize the background model.")
	}
	return worker.runner
}

func releaseScoreValue(t *testing.T, key string) string {
	t.Helper()
	name := "COMPOZY_SCORE_" + key
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		t.Fatalf("Set %s before the release run.", name)
	}
	return value
}

func releaseScoreOutput(t *testing.T) *json.Encoder {
	t.Helper()
	path := releaseScoreValue(t, "REPORT")
	if !filepath.IsAbs(path) {
		t.Fatal("Set an absolute path for the score report.")
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
	return json.NewEncoder(f)
}

func TestLiveFollowUpScore(t *testing.T) {
	route := extractionScoreRoute{
		provider: releaseScoreValue(t, "PROVIDER"), model: releaseScoreValue(t, "MODEL"),
		instance: releaseScoreValue(t, "INSTANCE"),
	}
	output := releaseScoreOutput(t)
	route.runner = liveScoreRunner(t)
	report, err := measureFollowUps(t, route)
	if writeErr := output.Encode(report); writeErr != nil {
		t.Fatal(writeErr)
	}
	if err != nil || !report.Passed {
		t.Fatalf("SC-006 failed after %d conversations. See the score report.", report.Completed)
	}
}

func TestLiveTriageScore(t *testing.T) {
	pair := triagescore.Pair{
		Provider: releaseScoreValue(t, "PROVIDER"),
		Agent:    releaseScoreValue(t, "MODEL"), AgentInstance: releaseScoreValue(t, "INSTANCE"),
		Economy: releaseScoreValue(t, "ECONOMY_MODEL"), EconomyInstance: releaseScoreValue(t, "ECONOMY_INSTANCE"),
	}
	output := releaseScoreOutput(t)
	report, err := triagescore.Measure(t.Context(), liveScoreRunner(t), pair)
	if writeErr := output.Encode(report); writeErr != nil {
		t.Fatal(writeErr)
	}
	if err != nil || !report.Passed {
		t.Fatal("SC-007 failed. Keep the agent model. See the score report.")
	}
}
