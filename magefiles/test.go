//go:build mage

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/e2elane"
)

// Test runs unit tests only (no integration tag).
func Test() error {
	ctx := context.Background()
	testArgs, err := goUnitTestArgs(
		os.Getenv(goTestFullCheckptrEnvVar) == "1",
		os.Getenv(goTestUncachedEnvVar) == "1",
		goUnitTestPackageLimit(),
		os.Getenv(goCheckptrTimeoutEnvVar),
	)
	if err != nil {
		return err
	}
	invocations, err := goUnitTestInvocations(ctx)
	if err != nil {
		return err
	}
	jsonFileDir, err := ensureGoTestJSONFileDir()
	if err != nil {
		return err
	}
	for index, invocation := range invocations {
		args := gotestsumInvocationArgs(jsonFileDir, index, invocation.packages...)
		args = append(args, testArgs...)
		if len(invocation.tests) > 0 {
			args = append(args, "-run", exactGoTestRunPattern(invocation.tests))
		}
		if err := runGotestsum(ctx, nil, args...); err != nil {
			return err
		}
	}
	runSDK, err := shouldRunSDKGoTests(
		os.Getenv(goTestShardIndexEnvVar),
		os.Getenv(goTestShardTotalEnvVar),
	)
	if err != nil {
		return err
	}
	if !runSDK {
		return nil
	}
	return TestSDKGo(ctx)
}

// TestSDKGo runs the separate SDK module with the same bounded retry policy.
func TestSDKGo(ctx context.Context) error {
	jsonDir, err := ensureGoTestJSONFileDir()
	if err != nil {
		return err
	}
	jsonPath := ""
	if jsonDir != "" {
		jsonPath = filepath.Join(jsonDir, "gotest-sdk.json")
	}
	args := append(gotestsumJSONArgs(jsonPath, "./..."), goSDKTestFlags(os.Getenv(goTestUncachedEnvVar) == "1")...)
	return runGotestsumInDir(ctx, "sdk/go", nil, args...)
}

func ensureGoTestJSONFileDir() (string, error) {
	dir := strings.TrimSpace(os.Getenv(goTestJSONFileDirEnvVar))
	if dir == "" {
		return "", nil
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve gotestsum JSON dir: %w", err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create gotestsum JSON dir %q: %w", dir, err)
	}
	return dir, nil
}

func gotestsumRunnerArgs() []string {
	args := []string{"--format", "pkgname"}
	if os.Getenv("CI") != "" {
		args = append(args, fmt.Sprintf("--rerun-fails=%d", goTestRetryCount),
			fmt.Sprintf("--rerun-fails-max-failures=%d", goTestRetryFailureCap))
	}
	return args
}

func gotestsumInvocationArgs(jsonFileDir string, invocationIndex int, packages ...string) []string {
	return gotestsumInvocationArgsForStamp(jsonFileDir, os.Getenv(goTestShardIndexEnvVar), invocationIndex, packages...)
}

func gotestsumInvocationArgsForStamp(
	jsonFileDir string,
	stamp string,
	invocationIndex int,
	packages ...string,
) []string {
	if jsonFileDir == "" {
		return gotestsumJSONArgs("", packages...)
	}
	stamp = strings.TrimSpace(stamp)
	if stamp == "" {
		stamp = "all"
	}
	return gotestsumJSONArgs(
		filepath.Join(jsonFileDir, fmt.Sprintf("gotest-shard%s-%d.json", stamp, invocationIndex)),
		packages...)
}

// gotestsumJSONArgs keeps packages in --packages so reruns can reconstruct the
// command when go test flags follow --. An optional --jsonfile precedes packages.
func gotestsumJSONArgs(path string, packages ...string) []string {
	args := gotestsumRunnerArgs()
	if path != "" {
		args = append(args, "--jsonfile", path)
	}
	return append(args, "--packages", strings.Join(packages, " "), "--")
}

func shouldRunSDKGoTests(shardIndex, shardTotal string) (bool, error) {
	_, sharded, err := parseGoTestShard(shardIndex, shardTotal)
	if err != nil {
		return false, err
	}
	return !sharded, nil
}

func exactGoTestRunPattern(tests []string) string {
	quoted := make([]string, len(tests))
	for index, testName := range tests {
		quoted[index] = regexp.QuoteMeta(testName)
	}
	return "^(?:" + strings.Join(quoted, "|") + ")$"
}

// TestIntegration runs integration-tagged tests outside the dedicated E2E lanes.
func TestIntegration() error {
	preparedAt := time.Now()
	ctx := context.Background()
	processes, err := parseGoIntegrationProcesses(os.Getenv(goIntegrationProcessesEnvVar))
	if err != nil {
		return err
	}
	jsonFileDir, err := ensureGoTestJSONFileDir()
	if err != nil {
		return err
	}
	packageLimit := goIntegrationPackageLimit
	if strings.TrimSpace(os.Getenv(goTestPackageLimitEnvVar)) != "" {
		packageLimit = goUnitTestPackageLimit()
	}
	if processes > 1 {
		shard, group, err := goIntegrationShardAndGroup()
		if err != nil {
			return err
		}
		return runIntegrationMultiProcess(ctx, preparedAt, group, shard, processes, jsonFileDir, packageLimit)
	}
	invocations, err := goIntegrationTestInvocations(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("Integration preparation (package and source discovery): %s\n", time.Since(preparedAt))
	singleEnv := integrationGlobalDBUpgradeSlotsEnv(processes)
	for index, invocation := range invocations {
		args := goIntegrationInvocationArgs(jsonFileDir, index, invocation, packageLimit)
		startedAt := time.Now()
		err := runGotestsum(ctx, singleEnv, args...)
		fmt.Printf(
			"Integration invocation %d packages=%v wall=%s (remaining compilation, setup and execution)\n",
			index,
			invocation.packages,
			time.Since(startedAt),
		)
		if err != nil {
			return err
		}
	}
	return nil
}

func planIntegrationSubShardInvocations(
	group string,
	specs []goTestShard,
	tests map[string][]string,
	census *goTestCensus,
) ([][]goUnitTestInvocation, []string) {
	invocationsBySub := make([][]goUnitTestInvocation, len(specs))
	pkgSet := make(map[string]struct{})
	for idx, spec := range specs {
		invocationsBySub[idx] = goIntegrationTestInvocationsForShard(group, spec, tests, census)
		for _, inv := range invocationsBySub[idx] {
			for _, pkg := range inv.packages {
				pkgSet[pkg] = struct{}{}
			}
		}
	}
	packages := make([]string, 0, len(pkgSet))
	for pkg := range pkgSet {
		packages = append(packages, pkg)
	}
	slices.Sort(packages)
	return invocationsBySub, packages
}

func runIntegrationMultiProcess(
	ctx context.Context,
	preparedAt time.Time,
	group string,
	shard goTestShard,
	processes int,
	jsonFileDir string,
	packageLimit string,
) error {
	tests, census, err := discoverIntegrationInputs(ctx, group)
	if err != nil {
		return err
	}
	specs := integrationSubShardSpecs(shard, processes)
	invocationsBySub, packages := planIntegrationSubShardInvocations(group, specs, tests, census)
	fmt.Printf(
		"Integration preparation (discovery + %d-process plan): %s\n",
		processes,
		time.Since(preparedAt),
	)
	if err := precompileIntegrationPackages(ctx, packages); err != nil {
		return err
	}
	goCache, err := resolveGoEnvDir(ctx, "GOCACHE")
	if err != nil {
		return err
	}
	goModCache, err := resolveGoEnvDir(ctx, "GOMODCACHE")
	if err != nil {
		return err
	}
	isoRoot, err := os.MkdirTemp("", "compozy-integration-subshards-")
	if err != nil {
		return fmt.Errorf("create integration sub-shard root: %w", err)
	}
	defer func() {
		// Best-effort cleanup of ephemeral per-sub-shard temp roots; never mask test failures.
		if rmErr := os.RemoveAll(isoRoot); rmErr != nil {
			fmt.Printf("Warning: remove integration sub-shard root %q: %v\n", isoRoot, rmErr)
		}
	}()
	specIndex := make(map[int]int, len(specs))
	for idx, spec := range specs {
		specIndex[spec.index] = idx
	}
	return runIntegrationSubShards(ctx, specs, func(runCtx context.Context, sub goTestShard) error {
		return runIntegrationSubShardInvocations(
			runCtx,
			isoRoot,
			sub,
			processes,
			goCache,
			goModCache,
			jsonFileDir,
			packageLimit,
			invocationsBySub[specIndex[sub.index]],
		)
	})
}

func runIntegrationSubShardInvocations(
	ctx context.Context,
	isoRoot string,
	sub goTestShard,
	processes int,
	goCache string,
	goModCache string,
	jsonFileDir string,
	packageLimit string,
	invocations []goUnitTestInvocation,
) error {
	subEnv, err := integrationSubShardEnv(isoRoot, sub, processes, goCache, goModCache)
	if err != nil {
		return err
	}
	stamp := strconv.Itoa(sub.index)
	for invIdx, invocation := range invocations {
		args := goIntegrationInvocationArgsForStamp(jsonFileDir, stamp, invIdx, invocation, packageLimit)
		startedAt := time.Now()
		runErr := runGotestsum(ctx, subEnv, args...)
		fmt.Printf(
			"Integration sub-shard %d/%d invocation %d packages=%v wall=%s\n",
			sub.index+1,
			sub.total,
			invIdx,
			invocation.packages,
			time.Since(startedAt),
		)
		if runErr != nil {
			return runErr
		}
	}
	return nil
}

func precompileIntegrationPackages(ctx context.Context, packages []string) error {
	if len(packages) == 0 {
		return nil
	}
	binDir, err := os.MkdirTemp("", "compozy-integration-precompile-")
	if err != nil {
		return fmt.Errorf("create integration precompile dir: %w", err)
	}
	defer func() {
		// Best-effort cleanup of ephemeral precompile scratch directory; never mask build errors.
		if rmErr := os.RemoveAll(binDir); rmErr != nil {
			fmt.Printf("Warning: remove integration precompile dir %q: %v\n", binDir, rmErr)
		}
	}()
	startedAt := time.Now()
	for idx, pkg := range packages {
		outPath := filepath.Join(binDir, fmt.Sprintf("pkg-%d.test", idx))
		args := []string{
			"test",
			"-race",
			"-gcflags=" + moderncCheckptrFlag,
			"-tags",
			"integration",
			"-c",
			"-o",
			outPath,
			pkg,
		}
		if err := runRaceEnabledGoCommand(ctx, nil, args...); err != nil {
			return fmt.Errorf("precompile integration package %s: %w", pkg, err)
		}
		// Best-effort early unlink to reclaim disk space; deferred binDir removal cleans up any remainder.
		if rmErr := os.Remove(outPath); rmErr != nil && !os.IsNotExist(rmErr) {
			fmt.Printf("Warning: remove precompiled integration binary %q: %v\n", outPath, rmErr)
		}
	}
	fmt.Printf("Precompiled %d integration test binaries in %s\n", len(packages), time.Since(startedAt))
	return nil
}

func resolveGoEnvDir(ctx context.Context, key string) (string, error) {
	if val := strings.TrimSpace(os.Getenv(key)); val != "" {
		return val, nil
	}
	out, err := exec.CommandContext(ctx, "go", "env", key).Output()
	if err != nil {
		return "", fmt.Errorf("resolve go env %s: %w", key, err)
	}
	return strings.TrimSpace(string(out)), nil
}

func goIntegrationInvocationArgs(
	jsonFileDir string,
	invocationIndex int,
	invocation goUnitTestInvocation,
	packageLimit string,
) []string {
	return goIntegrationInvocationArgsForStamp(
		jsonFileDir,
		os.Getenv(goTestShardIndexEnvVar),
		invocationIndex,
		invocation,
		packageLimit,
	)
}

func goIntegrationInvocationArgsForStamp(
	jsonFileDir string,
	stamp string,
	invocationIndex int,
	invocation goUnitTestInvocation,
	packageLimit string,
) []string {
	args := gotestsumInvocationArgsForStamp(jsonFileDir, stamp, invocationIndex, invocation.packages...)
	args = append(args, goIntegrationTestSafetyArgs()...)
	// TestIntegration runs invocations sequentially, so a single-package
	// invocation already executes at most one test binary at a time. Passing -p
	// (including CI's COMPOZY_GO_TEST_P=1) to a single-package `go test` only
	// throttles dependency compilation to one core; reserve -p for multi-package
	// invocations (use GOMAXPROCS when capping compiler parallelism).
	if len(invocation.packages) > 1 {
		args = append(args, "-p", packageLimit)
	}
	args = append(args, "-timeout", goIntegrationTestTimeout, "-tags", "integration")
	if len(invocation.tests) > 0 {
		args = append(args, "-run", exactGoTestRunPattern(invocation.tests))
	}
	return args
}

func runIntegrationSuite(ctx context.Context, suite e2elane.GoSuite, env map[string]string) error {
	artifactDir, err := os.MkdirTemp("", "compozy-e2e-artifacts-")
	if err != nil {
		return fmt.Errorf("create e2e artifact directory: %w", err)
	}
	// Keep evidence after the test process exits; CI uploads this existing E2E prefix.
	fmt.Printf("E2E artifacts: %s\n", artifactDir)
	jsonDir, err := ensureGoTestJSONFileDir()
	if err != nil {
		return err
	}
	// Each runtime suite has its own receipt; never overwrite an earlier suite.
	if jsonDir == "" {
		jsonDir = artifactDir
	}
	jsonPath := filepath.Join(jsonDir, "gotest-"+filepath.Base(artifactDir)+".json")
	args := gotestsumJSONArgs(jsonPath, suite.Packages...)
	args = append(args,
		"-race",
		"-p",
		goIntegrationPackageLimit,
		"-parallel=4",
		"-timeout",
		goE2ETestTimeout,
		"-count=1",
		"-artifacts",
		"-outputdir",
		artifactDir,
		"-tags",
		"integration",
	)
	if strings.TrimSpace(suite.Run) != "" {
		args = append(args, "-run", suite.Run)
	}
	if err := runGotestsum(ctx, env, args...); err != nil {
		return err
	}
	return requireIntegrationTestRun(jsonPath, suite)
}

func requireIntegrationTestRun(path string, suite e2elane.GoSuite) error {
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open E2E receipt: %w", err)
	}
	defer file.Close()

	decoder := json.NewDecoder(file)
	for {
		var event gotestsumEvent
		err := decoder.Decode(&event)
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("no E2E test started in %v for pattern %q", suite.Packages, suite.Run)
		}
		if err != nil {
			return fmt.Errorf("decode E2E receipt %q: %w", path, err)
		}
		if event.Action == "run" && event.Test != "" {
			return nil
		}
	}
}

func runGotestsum(ctx context.Context, env map[string]string, args ...string) error {
	return runGotestsumInDir(ctx, ".", env, args...)
}

func runGotestsumInDir(ctx context.Context, dir string, env map[string]string, args ...string) error {
	if hasPinnedTool("gotestsum", gotestsumVersion, "--version") {
		if dir == "." {
			return runRaceEnabledCommand(ctx, env, "gotestsum", args...)
		}
		return runRaceEnabledCommandInDir(ctx, dir, env, "gotestsum", args...)
	}
	goArgs := append([]string{"run", "gotest.tools/gotestsum@" + gotestsumVersion}, args...)
	if dir == "." {
		return runRaceEnabledGoCommand(ctx, env, goArgs...)
	}
	return runRaceEnabledCommandInDir(ctx, dir, env, "go", goArgs...)
}
