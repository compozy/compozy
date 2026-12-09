//go:build integration

package e2e

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	compozycontract "github.com/compozy/compozy/internal/api/contract"
	compozyconfig "github.com/compozy/compozy/internal/config"
	extensionpkg "github.com/compozy/compozy/internal/extension"
)

const (
	TranscriptFixtureName = "fixture"
	TranscriptFixtureID   = "ext.fixture.issue_card"
)

func BuildTranscriptComponentFixture(t *testing.T, version, counter string) *extensionpkg.BuildResult {
	t.Helper()
	return BuildTranscriptComponentActionFixture(t, version, counter, true)
}

func BuildTranscriptComponentActionFixture(
	t *testing.T,
	version, counter string,
	promptGrant bool,
) *extensionpkg.BuildResult {
	t.Helper()
	return buildTranscriptFixture(t, t.TempDir(), version, counter, promptGrant, false)
}

func BuildTranscriptComponentLiveFixture(
	t *testing.T,
	dir, version, counter string,
	requiredEnv ...string,
) *extensionpkg.BuildResult {
	t.Helper()
	return buildTranscriptFixture(t, dir, version, counter, true, true, requiredEnv...)
}

func buildTranscriptFixture(
	t *testing.T, dir, version, counter string, promptGrant, live bool, requiredEnv ...string,
) *extensionpkg.BuildResult {
	t.Helper()
	root := mustRepoRoot(t)
	src, err := os.ReadFile(filepath.Join(root, "internal", "components", "testdata", "render-fixture.ts"))
	if err != nil {
		t.Fatal(err)
	}
	sdk := filepath.Join(root, "sdk", "typescript", "src")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	src = []byte(strings.NewReplacer(
		"__SDK_ROOT__", filepath.ToSlash(sdk), "__FIXTURE_VERSION__", version, "__COUNTER_PATH__", counter,
		"__LIVE_ENABLED__", strconv.FormatBool(live),
		"__REQUIRED_ENV__", strings.Join(requiredEnv, ","),
	).Replace(string(src)))
	if !promptGrant {
		src = []byte(strings.Replace(string(src), `permissions: { requires: ["sessions/prompt"] },`, "", 1))
	}
	if err := os.WriteFile(filepath.Join(dir, "index.ts"), src, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"scripts":{
		"build":"bun build index.ts --target=node --format=cjs --outfile=dist/index.cjs",
		"start":"node dist/index.cjs"
	}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := extensionpkg.BuildBundle(t.Context(), extensionpkg.BuildRequest{SourceDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func StartTranscriptComponentHarness(t *testing.T, agents ...MockAgentSpec) *RuntimeHarness {
	t.Helper()
	fixture := BuildTranscriptComponentFixture(t, "0.1.0", filepath.Join(t.TempDir(), "renders.log"))
	harness := StartRuntimeHarness(t, &RuntimeHarnessOptions{
		ConfigSeed: ConfigSeedOptions{Mutate: func(cfg *compozyconfig.Config) {
			cfg.Extensions.Trust.AllowUnverified = true
		}},
		MockAgents: agents,
	})
	installed, err := harness.InstallExtension(t.Context(), compozycontract.InstallExtensionRequest{
		Source: compozycontract.InstallExtensionSourceLocalPath, Ref: fixture.GenerationDir,
		AllowUnverified: true, Enable: true,
	})
	if err != nil || installed.Name != TranscriptFixtureName || !installed.Enabled {
		t.Fatalf("install transcript fixture = %+v, %v", installed, err)
	}
	return harness
}
