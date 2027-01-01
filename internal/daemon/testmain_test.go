package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/compozy/compozy/internal/store/globaldb"
	"github.com/compozy/compozy/internal/testutil/extfixture"
	"github.com/compozy/compozy/internal/testutil/mcpfixture"
	"github.com/compozy/compozy/internal/testutil/storeseed"
)

const (
	deadEntityMCPHelperEnv  = "COMPOZY_TEST_DEAD_ENTITY_MCP_HELPER"
	systemdServiceHelperEnv = "COMPOZY_TEST_SYSTEMD_SERVICE_HELPER"
	agyBridgeFakeHelperEnv  = "COMPOZY_TEST_AGY_BRIDGE_HELPER"
)

var daemonTestStoreSeed *storeseed.Seed

func TestMain(m *testing.M) {
	os.Exit(runDaemonTests(m))
}

func runDaemonTests(m *testing.M) (code int) {
	if isDaemonTestHelperProcess() {
		return m.Run()
	}
	defer func() {
		if err := mcpfixture.CleanupStdioBinary(context.Background()); err != nil {
			reportDaemonTestMainError("cleanup stdio mcp fixture: %v", err)
			if code == 0 {
				code = 1
			}
		}
		if err := extfixture.CleanupActivationBinary(context.Background()); err != nil {
			reportDaemonTestMainError("cleanup activation extension fixture: %v", err)
			if code == 0 {
				code = 1
			}
		}
	}()
	testHome, err := os.MkdirTemp("", "compozy-daemon-test-home-")
	if err != nil {
		reportDaemonTestMainError("create isolated home: %v", err)
		return 1
	}
	defer os.RemoveAll(testHome)
	if err := os.Setenv("COMPOZY_HOME", testHome); err != nil {
		reportDaemonTestMainError("set isolated home: %v", err)
		return 1
	}
	seed, err := storeseed.NewGlobal(context.Background())
	if err != nil {
		reportDaemonTestMainError("create store seed: %v", err)
		return 1
	}
	defer func() {
		if err := seed.Close(); err != nil {
			reportDaemonTestMainError("close store seed: %v", err)
			if code == 0 {
				code = 1
			}
		}
	}()

	daemonTestStoreSeed = seed
	if err := prebuildDaemonIntegrationFixtures(); err != nil {
		reportDaemonTestMainError("prebuild daemon integration fixtures: %v", err)
		return 1
	}
	return m.Run()
}

func isDaemonTestHelperProcess() bool {
	// Restart helpers use the parent's database copy or only open a listener.
	if os.Getenv("TEST_RESTART_CRASH") != "" || os.Getenv("TEST_RESTART_LISTEN") != "" ||
		os.Getenv("COMPOZY_TEST_NOTE_LISTENER") != "" {
		return true
	}
	for _, name := range []string{
		"COMPOZY_DAEMON_GOLEAK_HELPER",
		"COMPOZY_GATE_DETACHED_HOLDER",
		"COMPOZY_TEST_DAEMON_ENV_HELPER",
		"COMPOZY_TEST_DAEMON_EXTENSION_HELPER",
		"COMPOZY_TEST_DAEMON_SESSION_STOP_HELPER",
		deadEntityMCPHelperEnv,
		systemdServiceHelperEnv,
		agyBridgeFakeHelperEnv,
		settingsMCPStdioCrashHelperEnv,
		"COMPOZY_TEST_NIGHTLY_COMBINED_HELPER",
	} {
		if os.Getenv(name) == "1" {
			return true
		}
	}
	return false
}

func openDaemonTestGlobalDBAtPath(ctx context.Context, path string) (*globaldb.GlobalDB, error) {
	if _, err := os.Stat(path); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("stat daemon test global database %q: %w", path, err)
		}
		if err := daemonTestStoreSeed.Clone(path); err != nil {
			return nil, fmt.Errorf("clone daemon test store seed to %q: %w", path, err)
		}
	}
	return globaldb.OpenGlobalDB(ctx, path)
}

func reportDaemonTestMainError(format string, args ...any) {
	// Best-effort stderr diagnostic during test process setup/teardown; callers still return exit code 1.
	_, _ = fmt.Fprintf(os.Stderr, "daemon tests: "+format+"\n", args...)
}
