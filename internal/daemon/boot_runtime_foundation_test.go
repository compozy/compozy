package daemon

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	compozyconfig "github.com/compozy/compozy/internal/config"
	profilepkg "github.com/compozy/compozy/internal/profile"
	"github.com/compozy/compozy/internal/redact"
)

const bootProfileRedactionHelperEnv = "COMPOZY_TEST_BOOT_PROFILE_REDACTION_HELPER"

type staticBootProfileResolver string

func (r staticBootProfileResolver) ActiveProfileLayer(context.Context) (profilepkg.ActiveLayer, error) {
	return profilepkg.ActiveLayer{ProfileName: string(r)}, nil
}

// Invariant: the active profile layer is applied before redaction is frozen, so a profile's
// redact.enabled reaches both the reconciled config and the process snapshot. Owner: daemon boot.
func TestApplyBootRuntimeProfileFreezesProfileRedaction(t *testing.T) {
	if os.Getenv(bootProfileRedactionHelperEnv) == "1" {
		t.Run("Should freeze the profile's redaction value", func(t *testing.T) {
			testApplyBootRuntimeProfileFreezesProfileRedaction(t)
		})
		return
	}

	t.Parallel()
	t.Run("Should freeze the profile's redaction value in an isolated process", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(
			ctx,
			os.Args[0],
			"-test.run=^TestApplyBootRuntimeProfileFreezesProfileRedaction$",
		)
		cmd.Env = append(os.Environ(), bootProfileRedactionHelperEnv+"=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("boot profile redaction helper error = %v\n%s", err, output)
		}
	})
}

func testApplyBootRuntimeProfileFreezesProfileRedaction(t *testing.T) {
	homePaths := testHomePaths(t)
	profileDir := filepath.Join(homePaths.ProfilesDir, "pv1")
	if err := os.MkdirAll(profileDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", profileDir, err)
	}
	if err := os.WriteFile(
		filepath.Join(profileDir, compozyconfig.ConfigName),
		[]byte("[redact]\nenabled = false\n"),
		0o600,
	); err != nil {
		t.Fatalf("WriteFile(profile config) error = %v", err)
	}

	cfg := compozyconfig.DefaultWithHome(homePaths)
	cfg.Redact.Enabled = true
	if err := applyBootRuntimeProfile(
		t.Context(), homePaths, staticBootProfileResolver("pv1"), &cfg,
	); err != nil {
		t.Fatalf("applyBootRuntimeProfile() error = %v", err)
	}
	if cfg.Redact.Enabled {
		t.Fatal("profile redact.enabled was not applied to the boot config")
	}
	if redact.Enabled() {
		t.Fatal("process redaction snapshot kept the global value instead of the profile value")
	}
}
