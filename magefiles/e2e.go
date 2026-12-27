//go:build mage

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/e2elane"
)

// TestE2ERuntime runs the PR-required daemon/runtime E2E lane without sweeping every integration package.
func TestE2ERuntime(ctx context.Context) error {
	return runE2ELane(ctx, e2elane.LaneRuntime)
}

// TestE2EWeb runs the daemon-served Playwright E2E lane for shipped browser workflows.
func TestE2EWeb(ctx context.Context) error {
	return runE2ELane(ctx, e2elane.LaneWeb)
}

// TestE2E runs the default PR-required runtime and browser E2E lanes.
func TestE2E(ctx context.Context) error {
	return runE2ELane(ctx, e2elane.LaneCombined)
}

// TestE2ENightly runs the combined E2E lane plus the extension lifecycle.
func TestE2ENightly(ctx context.Context) error {
	return runE2ELane(ctx, e2elane.LaneNightly)
}

// TestE2ENightlyOnly runs the extension lifecycle in a daemon-served browser.
func TestE2ENightlyOnly(ctx context.Context) error {
	return runE2ELane(ctx, e2elane.LaneNightlyOnly)
}

func ensureE2EAssets() error {
	return ensureE2EAssetsWith(
		e2eCodegenCheckForEnv(os.Getenv(codegenCheckedEnvVar), CodegenCheck),
		ExtensionSDKBuild,
		WebBuild,
	)
}

func e2eCodegenCheckForEnv(checked string, codegenCheck func() error) func() error {
	if checked == "1" {
		return func() error { return nil }
	}
	return codegenCheck
}

func ensureE2EAssetsWith(codegenCheck, extensionSDKBuild, webBuild func() error) error {
	if err := codegenCheck(); err != nil {
		return fmt.Errorf("check generated e2e contracts: %w", err)
	}
	if err := extensionSDKBuild(); err != nil {
		return fmt.Errorf("build extension SDKs for e2e fixtures: %w", err)
	}
	if err := webBuild(); err != nil {
		return fmt.Errorf("build current web assets: %w", err)
	}
	return nil
}

func runE2ELane(ctx context.Context, lane e2elane.Lane) (runErr error) {
	releaseLock := acquireVerifyLock()
	defer releaseLock()

	plan, err := e2elane.PlanForLane(lane)
	if err != nil {
		return err
	}

	if err := ctx.Err(); err != nil {
		return err
	}

	if shouldEnsureWebBundle(plan) {
		if err := ensureE2EAssets(); err != nil {
			return err
		}
	}

	laneEnv, err := prepareE2ELaneEnv(ctx, len(plan.GoSuites) > 0, plan.RequiresDaemonServedBrowser)
	if err != nil {
		return err
	}
	defer func() {
		if cleanupErr := laneEnv.Cleanup(); cleanupErr != nil {
			runErr = errors.Join(runErr, fmt.Errorf("cleanup e2e lane environment: %w", cleanupErr))
		}
	}()

	for _, suite := range plan.GoSuites {
		if err := runIntegrationSuite(ctx, suite, laneEnv.Values); err != nil {
			return err
		}
	}

	for _, suite := range plan.ScriptSuites {
		if err := runCommandInDirWithEnv(ctx, suite.Dir, laneEnv.Values, "bun", "run", suite.Script); err != nil {
			return err
		}
	}

	return nil
}

func shouldEnsureWebBundle(plan e2elane.Plan) bool {
	return len(plan.GoSuites) > 0 || plan.RequiresDaemonServedBrowser
}

type e2eLaneEnv struct {
	Values  map[string]string
	cleanup func() error
}

func (env e2eLaneEnv) Cleanup() error {
	if env.cleanup == nil {
		return nil
	}
	return env.cleanup()
}

func prepareE2ELaneEnv(ctx context.Context, needStampedDaemon, needWebBinaries bool) (e2eLaneEnv, error) {
	values := map[string]string{}
	var cleanups []func() error

	cleanups, err := addLaneBinary(ctx, values, cleanups, daemonBinaryEnvVar, cliBinary, buildDaemonBinary)
	if err != nil {
		return e2eLaneEnv{}, err
	}
	cleanups, err = addLaneBinary(ctx, values, cleanups, driverBinaryEnvVar, "acpmock-driver", buildDriverBinary)
	if err != nil {
		return e2eLaneEnv{}, errors.Join(err, runCleanups(cleanups))
	}
	if needWebBinaries {
		cleanups, err = addWebLaneBinaries(ctx, values, cleanups)
		if err != nil {
			return e2eLaneEnv{}, errors.Join(err, runCleanups(cleanups))
		}
	}
	if needStampedDaemon {
		// Catalog compilation is fixture preparation, outside each distribution scenario's deadline.
		cleanups, err = addLaneBinary(
			ctx, values, cleanups, catalogBinaryEnvVar, "compozy-catalog", buildCatalogBinary,
		)
		if err != nil {
			return e2eLaneEnv{}, errors.Join(err, runCleanups(cleanups))
		}
		cleanups, err = addLaneBinary(
			ctx, values, cleanups, stampedDaemonBinaryEnvVar, "compozy-stamped", buildStampedDaemonBinary,
		)
		if err != nil {
			return e2eLaneEnv{}, errors.Join(err, runCleanups(cleanups))
		}
	}
	if _, err := os.Stat(webDistIndex); err == nil {
		absWebDistDir, absErr := filepath.Abs(webDistDir)
		if absErr != nil {
			return e2eLaneEnv{}, errors.Join(
				fmt.Errorf("resolve %s for e2e lane: %w", webDistDir, absErr),
				runCleanups(cleanups),
			)
		}
		values[webDistDirEnvVar] = absWebDistDir
	} else if !errors.Is(err, os.ErrNotExist) {
		return e2eLaneEnv{}, errors.Join(err, runCleanups(cleanups))
	}

	return e2eLaneEnv{
		Values: values,
		cleanup: func() error {
			return runCleanups(cleanups)
		},
	}, nil
}

// addLaneBinary resolves or builds an optional lane binary and exports its
// path under envVar.
func addLaneBinary(
	ctx context.Context,
	values map[string]string,
	cleanups []func() error,
	envVar string,
	name string,
	build func(ctx context.Context, outputPath string) error,
) ([]func() error, error) {
	path, cleanup, err := resolveOrBuildLaneBinary(envVar, func(outputPath string) error {
		return build(ctx, outputPath)
	}, name)
	if err != nil {
		return cleanups, err
	}
	values[envVar] = path
	return append(cleanups, cleanup), nil
}

func addWebLaneBinaries(
	ctx context.Context,
	values map[string]string,
	cleanups []func() error,
) ([]func() error, error) {
	cleanups, err := addLaneBinary(
		ctx, values, cleanups, dbSeederBinaryEnvVar, "runtime-database-seeder", buildDatabaseSeederBinary,
	)
	if err != nil || os.Getenv("COMPOZY_E2E_PERF") == "1" {
		return cleanups, err
	}
	// Playwright starts and stops a fresh lab for each selected remote scenario.
	cleanups, err = addLaneBinary(
		ctx, values, cleanups, "COMPOZY_E2E_REMOTETEST_BIN", "remotetest", buildRemoteTestBinary,
	)
	if err != nil {
		return cleanups, err
	}
	// The approval scenario needs the synthetic 1Password source, which only this daemon has.
	cleanups, err = addLaneBinary(
		ctx,
		values,
		cleanups,
		"COMPOZY_E2E_CREDENTIAL_DAEMON_BIN",
		"credential-daemon",
		buildCredentialDaemonBinary,
	)
	if err != nil {
		return cleanups, err
	}
	// Only the scenarios of the Chrome login import use this daemon. All other tests keep the production one.
	return addLaneBinary(
		ctx,
		values,
		cleanups,
		"COMPOZY_E2E_LOGIN_IMPORT_DAEMON_BIN",
		"login-import-daemon",
		buildLoginImportDaemonBinary,
	)
}

func buildDaemonBinary(ctx context.Context, outputPath string) error {
	return runCommandInDir(
		ctx, ".", "go", "build", "-ldflags", buildLDFlags(), "-o", outputPath, "./cmd/compozy",
	)
}

func buildDriverBinary(ctx context.Context, outputPath string) error {
	return runCommandInDir(
		ctx, ".", "go", "build", "-o", outputPath, "./internal/testutil/acpmock/cmd/acpmock-driver",
	)
}

func buildCatalogBinary(ctx context.Context, outputPath string) error {
	return runCommandInDir(
		ctx, ".", "go", "build", "-o", outputPath, "./cmd/compozy-catalog",
	)
}

func buildRemoteTestBinary(ctx context.Context, outputPath string) error {
	return runCommandInDir(
		ctx, ".", "go", "build", "-tags", "integration",
		"-o", outputPath, "./internal/testutil/remotetest/cmd/remotetest",
	)
}

func buildCredentialDaemonBinary(ctx context.Context, outputPath string) error {
	return runCommandInDir(
		ctx, ".", "go", "build", "-tags", "integration", "-ldflags", buildLDFlags(),
		"-o", outputPath, "./cmd/compozy",
	)
}

func buildLoginImportDaemonBinary(ctx context.Context, outputPath string) error {
	return runCommandInDir(
		ctx, ".", "go", "build", "-ldflags", buildLDFlags(),
		"-o", outputPath, "./web/e2e/fixtures/login-import-daemon",
	)
}

func buildDatabaseSeederBinary(ctx context.Context, outputPath string) error {
	return runCommandInDir(
		ctx, ".", "go", "build", "-p", "2",
		"-o", outputPath, "./web/e2e/fixtures/runtime-database-seeder",
	)
}

func buildStampedDaemonBinary(ctx context.Context, outputPath string) error {
	return runCommandInDir(
		ctx, ".", "go", "build", "-ldflags",
		"-X github.com/compozy/compozy/internal/version.Version=v0.7.9",
		"-o", outputPath, "./cmd/compozy",
	)
}

func resolveOrBuildLaneBinary(
	envVar string,
	build func(string) error,
	name string,
) (string, func() error, error) {
	if override := strings.TrimSpace(os.Getenv(envVar)); override != "" {
		overridePath, err := resolveLaneBinaryOverride(envVar, override)
		if err != nil {
			return "", nil, err
		}
		return overridePath, noopCleanup, nil
	}

	buildDir, err := os.MkdirTemp("", "compozy-e2e-lane-")
	if err != nil {
		return "", nil, err
	}
	outputPath := filepath.Join(buildDir, laneBinaryName(name))
	if err := build(outputPath); err != nil {
		return "", nil, errors.Join(
			fmt.Errorf("build %s e2e lane binary: %w", name, err),
			cleanupLaneBuildDir(buildDir),
		)
	}
	return outputPath, func() error {
		return cleanupLaneBuildDir(buildDir)
	}, nil
}

func resolveLaneBinaryOverride(envVar, override string) (string, error) {
	overridePath := override
	if !filepath.IsAbs(overridePath) {
		absPath, err := filepath.Abs(overridePath)
		if err != nil {
			return "", fmt.Errorf("resolve %s override %q: %w", envVar, override, err)
		}
		overridePath = absPath
	}

	info, err := os.Stat(overridePath)
	if err != nil {
		return "", fmt.Errorf("%s points to %q: %w", envVar, overridePath, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s points to directory %q: %w", envVar, overridePath, errLaneBinaryOverrideDirectory)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o111 == 0 {
		return "", fmt.Errorf(
			"%s points to non-executable file %q: %w",
			envVar,
			overridePath,
			errLaneBinaryOverrideNotExecutable,
		)
	}
	return overridePath, nil
}

func noopCleanup() error {
	return nil
}

func runCleanups(cleanups []func() error) error {
	var joined error
	for _, cleanup := range slices.Backward(cleanups) {
		if err := cleanup(); err != nil {
			joined = errors.Join(joined, err)
		}
	}
	return joined
}

func cleanupLaneBuildDir(path string) error {
	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("remove e2e lane build dir %q: %w", path, err)
	}
	return nil
}

func laneBinaryName(name string) string {
	if strings.EqualFold(filepath.Ext(name), ".exe") {
		return name
	}
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}
