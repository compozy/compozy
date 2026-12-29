//go:build integration && !windows

package acp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/compozy/compozy/internal/acpadapter"
	shellquote "github.com/kballard/go-shellquote"
)

// Invariant: each pinned adapter completes the production initialize handshake without a login, session, or prompt.
// Owner: ACP client, opt-in external integration suite.
func TestACPIntegrationAdapterHandshakes(t *testing.T) {
	if os.Getenv("COMPOZY_TEST_ACP_BASELINES") != "1" {
		t.Skip("set COMPOZY_TEST_ACP_BASELINES=1 to install the locked adapters from npm")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal(err)
	}
	adapters, err := acpadapter.Adapters()
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"claude-agent-acp", "codex-acp", "pi-acp"} {
		t.Run("Should initialize "+id, func(t *testing.T) {
			t.Parallel()
			index := slices.IndexFunc(adapters, func(a acpadapter.Adapter) bool { return a.ID == id })
			if index < 0 {
				t.Fatalf("no locked adapter for %s", id)
			}
			// Only npm needs the network. The adapter receives no account, repository, or runner settings.
			env := []string{
				"HOME=" + t.TempDir(), "TMPDIR=" + t.TempDir(),
				"PATH=" + filepath.Dir(node) + ":/usr/bin:/bin",
				"CI=true", "DO_NOT_TRACK=1",
			}
			if id == "codex-acp" {
				// The managed bridge omits the duplicate CLI. Keep the host CLI
				// outside the adapter store and expose it only to Codex.
				cli := os.Getenv("COMPOZY_TEST_CODEX_CLI")
				if !filepath.IsAbs(cli) {
					t.Fatal("COMPOZY_TEST_CODEX_CLI must identify the native Codex executable")
				}
				env = append(env, "CODEX_PATH="+cli)
			}
			manager, err := acpadapter.New(acpadapter.Options{
				Root: t.TempDir(), Handshake: VerifyAdapter,
				Environment: func() []string {
					return append(
						slices.Clone(env),
						"npm_config_ignore_scripts=true",
						"npm_config_update_notifier=false",
					)
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				if err := manager.Shutdown(ctx); err != nil {
					t.Errorf("stop adapter installer: %v", err)
				}
			}()
			installCtx, cancelInstall := context.WithTimeout(t.Context(), 3*time.Minute)
			lease, err := manager.Acquire(installCtx, id, acpadapter.Request{})
			cancelInstall()
			if err != nil {
				t.Fatal(err)
			}
			defer lease.Release()
			if lease.Version != adapters[index].Baseline {
				t.Fatalf("installed %s, want locked version %s", lease.Version, adapters[index].Baseline)
			}
			opts, err := normalizeAuthStartOpts(SessionInspectionRequest{
				AgentName: id, Command: shellquote.Join(node, lease.Entry), Cwd: t.TempDir(), Env: env,
			})
			if err != nil {
				t.Fatal(err)
			}
			driver := New(WithLogger(inspectionLogger()))
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			defer cancel()
			started := time.Now()
			process, err := driver.startInitializedProcess(ctx, opts)
			if process != nil {
				defer stopProcess(t, driver, process)
			}
			if err != nil {
				t.Fatalf("initialize %s@%s: %v", id, lease.Version, err)
			}
			t.Logf("%s@%s completed launch and initialize in %s", id, lease.Version, time.Since(started))
		})
	}
}
