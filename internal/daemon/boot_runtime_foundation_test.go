package daemon

import (
	"context"
	"fmt"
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

// Invariant: profile redaction settings cannot weaken or broaden the process-wide global policy.
// Owner: daemon boot.
func TestApplyBootRuntimeProfileKeepsGlobalRedaction(t *testing.T) {
	if os.Getenv(bootProfileRedactionHelperEnv) == "1" {
		t.Run("Should keep the process snapshot on the global value", func(t *testing.T) {
			testApplyBootRuntimeProfileKeepsGlobalRedaction(t)
		})
		return
	}

	t.Parallel()
	t.Run("Should preserve the global setting in an isolated process", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		cmd := exec.CommandContext(
			ctx,
			os.Args[0],
			"-test.run=^TestApplyBootRuntimeProfileKeepsGlobalRedaction$",
		)
		cmd.Env = append(os.Environ(), bootProfileRedactionHelperEnv+"=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("boot profile redaction helper error = %v\n%s", err, output)
		}
	})
}

func testApplyBootRuntimeProfileKeepsGlobalRedaction(t *testing.T) {
	homePaths := testHomePaths(t)
	profileDir := filepath.Join(homePaths.ProfilesDir, "pv1")
	if err := os.MkdirAll(profileDir, 0o755); err != nil {
		t.Fatalf("MkdirAll(%q) error = %v", profileDir, err)
	}
	for _, test := range []struct {
		name           string
		globalEnabled  bool
		profileEnabled bool
	}{
		{name: "profile cannot disable global redaction", globalEnabled: true},
		{name: "profile cannot enable global redaction", profileEnabled: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			profileConfig := fmt.Sprintf("[redact]\nenabled = %t\n", test.profileEnabled)
			if err := os.WriteFile(
				filepath.Join(profileDir, compozyconfig.ConfigName),
				[]byte(profileConfig),
				0o600,
			); err != nil {
				t.Fatalf("WriteFile(profile config) error = %v", err)
			}
			cfg := compozyconfig.DefaultWithHome(homePaths)
			cfg.Redact.Enabled = test.globalEnabled
			if err := applyBootRuntimeProfile(
				t.Context(), homePaths, staticBootProfileResolver("pv1"), &cfg,
			); err != nil {
				t.Fatalf("applyBootRuntimeProfile() error = %v", err)
			}
			if cfg.Redact.Enabled != test.profileEnabled {
				t.Fatalf("profile redact.enabled = %t, want %t", cfg.Redact.Enabled, test.profileEnabled)
			}
			if redact.Enabled() != test.globalEnabled {
				t.Fatalf("process redaction snapshot = %t, want global value %t", redact.Enabled(), test.globalEnabled)
			}
		})
	}
}
