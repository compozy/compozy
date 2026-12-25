//go:build integration

package daemon

import (
	"os"
	"strings"

	"github.com/compozy/compozy/internal/testutil/acpmock"
)

const daemonACPMockDriverEnvVar = "COMPOZY_TEST_ACPMOCK_DRIVER_BIN"

// prebuildDaemonIntegrationFixtures builds the shared acpmock driver once before
// parallel integration tests run, avoiding lazy 45s build timeouts under CPU
// contention. In CI, COMPOZY_TEST_ACPMOCK_DRIVER_BIN is already prebuilt and
// DefaultDriverPath resolves it directly without invoking go build.
func prebuildDaemonIntegrationFixtures() error {
	driverPath, err := acpmock.DefaultDriverPath()
	if err != nil {
		return err
	}
	if strings.TrimSpace(os.Getenv(daemonACPMockDriverEnvVar)) == "" {
		return os.Setenv(daemonACPMockDriverEnvVar, driverPath)
	}
	return nil
}
