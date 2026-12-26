//go:build mage

package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	goIntegrationGroupEnvVar         = "COMPOZY_GO_INTEGRATION_GROUP"
	goIntegrationProcessesEnvVar     = "COMPOZY_GO_INTEGRATION_PROCESSES"
	goGlobalDBUpgradeSlotsEnvVar     = "COMPOZY_GO_GLOBALDB_UPGRADE_SLOTS"
	goIntegrationCloudAPIPackage     = compozyModulePath + "internal/cloud/api"
	goIntegrationStorePackage        = compozyModulePath + "internal/store"
	goIntegrationSplitShareThreshold = 0.5
)

// Integration selects only tests introduced by the integration build tag. Unit
// tests retain their race lane; the E2E plan owns runtime tests.
func goIntegrationTestInvocations(ctx context.Context) ([]goUnitTestInvocation, error) {
	shard, group, err := goIntegrationShardAndGroup()
	if err != nil {
		return nil, err
	}
	tests, census, err := discoverIntegrationInputs(ctx, group)
	if err != nil {
		return nil, err
	}
	return goIntegrationTestInvocationsForShard(group, shard, tests, census), nil
}

func goIntegrationShardAndGroup() (goTestShard, string, error) {
	shard, enabled, err := parseGoTestShard(os.Getenv(goTestShardIndexEnvVar), os.Getenv(goTestShardTotalEnvVar))
	if err != nil {
		return goTestShard{}, "", err
	}
	if !enabled {
		shard = goTestShard{total: 1}
	}
	group := os.Getenv(goIntegrationGroupEnvVar)
	if group != "" && group != "daemon" && group != "globaldb" && group != "other" {
		return goTestShard{}, "", fmt.Errorf("unknown integration shard group %q", group)
	}
	return shard, group, nil
}

func discoverIntegrationInputs(ctx context.Context, group string) (map[string][]string, *goTestCensus, error) {
	tests, err := listIntegrationTests(ctx, group)
	if err != nil {
		return nil, nil, err
	}
	census, err := loadGoTestCensus(goTestCensusPath)
	if err != nil {
		return nil, nil, err
	}
	if census != nil {
		census = census.Integration
	}
	return tests, census, nil
}

func goIntegrationTestInvocationsForShard(
	group string,
	shard goTestShard,
	tests map[string][]string,
	census *goTestCensus,
) []goUnitTestInvocation {
	packages := make([]string, 0, len(tests))
	for pkg := range tests {
		packages = append(packages, pkg)
	}
	invocations := partitionIntegrationInvocations(packages, tests, census, shard)
	fmt.Printf(
		"Go integration group %q shard %d/%d selected %d invocations\n",
		group, shard.index+1, shard.total, len(invocations),
	)
	return invocations
}

// Build the shared CLI before go test starts the package deadline. Only the
// dedicated daemon group needs it. Direct and ungrouped runs keep lazy builds.
func prepareDaemonIntegrationFixture(
	ctx context.Context,
	group string,
	hasWork bool,
	runGo func(context.Context, map[string]string, ...string) error,
) (e2eLaneEnv, error) {
	if group != "daemon" || !hasWork {
		return e2eLaneEnv{}, nil
	}
	values := make(map[string]string)
	build := func(ctx context.Context, path string) error {
		// Match internal/testutil/e2e.buildCompozyBinary, including the test process's CGO environment.
		started := time.Now()
		err := runGo(ctx, nil, "build", "-o", path, "./cmd/compozy")
		fmt.Printf("Daemon integration fixture build: %s\n", time.Since(started))
		return err
	}
	cleanups, err := addLaneBinary(ctx, values, nil, daemonBinaryEnvVar, cliBinary, build)
	if err != nil {
		return e2eLaneEnv{}, fmt.Errorf("prepare daemon integration fixture: %w", err)
	}
	return e2eLaneEnv{Values: values, cleanup: func() error { return runCleanups(cleanups) }}, nil
}

func parseGoIntegrationProcesses(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 1, nil
	}
	count, err := strconv.Atoi(trimmed)
	if err != nil || count < 1 {
		return 0, fmt.Errorf("%s must be a positive integer, got %q", goIntegrationProcessesEnvVar, raw)
	}
	return count, nil
}

func integrationSubShardSpecs(shard goTestShard, processes int) []goTestShard {
	if processes <= 1 {
		return []goTestShard{shard}
	}
	specs := make([]goTestShard, processes)
	total := shard.total * processes
	for proc := range processes {
		specs[proc] = goTestShard{
			index: shard.index + proc*shard.total,
			total: total,
		}
	}
	return specs
}

// integrationGlobalDBUpgradeSlotsEnv keeps runner-wide heavy globaldb migrations
// bounded at 2 across both single-process (2 slots) and multi-process (1 slot
// per process) invocations so concurrent -race upgrades do not thrash
// modernc.org/libc allocatorMu or oversubscribe a 4-vCPU runner.
func integrationGlobalDBUpgradeSlotsEnv(processes int) map[string]string {
	slots := 2
	if processes > 1 {
		slots = 1
	}
	return map[string]string{
		goGlobalDBUpgradeSlotsEnvVar: strconv.Itoa(slots),
	}
}

// integrationSubShardEnv isolates temporary and home roots per concurrent
// sub-shard OS process while sharing only GOCACHE (which holds Go build objects
// and the flock-guarded, content-hashed globaldb migration seed cache) and
// GOMODCACHE.
func integrationSubShardEnv(
	baseDir string,
	subShard goTestShard,
	processes int,
	goCache string,
	goModCache string,
) (map[string]string, error) {
	root := filepath.Join(baseDir, fmt.Sprintf("subshard-%d", subShard.index))
	dirs := map[string]string{
		"HOME":            filepath.Join(root, "home"),
		"TMPDIR":          filepath.Join(root, "tmp"),
		"GOTMPDIR":        filepath.Join(root, "gotmp"),
		"XDG_CONFIG_HOME": filepath.Join(root, "xdg-config"),
		"XDG_DATA_HOME":   filepath.Join(root, "xdg-data"),
		"XDG_CACHE_HOME":  filepath.Join(root, "xdg-cache"),
		"XDG_STATE_HOME":  filepath.Join(root, "xdg-state"),
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create integration sub-shard directory %q: %w", dir, err)
		}
	}
	env := make(map[string]string, len(dirs)+6)
	maps.Copy(env, dirs)
	if goCache != "" {
		env["GOCACHE"] = goCache
	}
	if goModCache != "" {
		env["GOMODCACHE"] = goModCache
	}
	env[goTestShardIndexEnvVar] = strconv.Itoa(subShard.index)
	env[goTestShardTotalEnvVar] = strconv.Itoa(subShard.total)
	env[goIntegrationProcessesEnvVar] = "1"
	maps.Copy(env, integrationGlobalDBUpgradeSlotsEnv(processes))
	return env, nil
}

// runIntegrationPlan runs store replays before the concurrent globaldb upgrades.
// The two packages share the runner, but the globaldb slot limit is process-local.
// Keep the planned indices so the two phases never overwrite each other's receipts.
func runIntegrationPlan(
	ctx context.Context,
	specs []goTestShard,
	plans [][]goUnitTestInvocation,
	run func(context.Context, goTestShard, int, goUnitTestInvocation) error,
) error {
	byShard := make(map[int][]goUnitTestInvocation, len(specs))
	var failures []error
	for i, sub := range specs {
		byShard[sub.index] = plans[i]
		for index, invocation := range plans[i] {
			if !slices.Contains(invocation.packages, goIntegrationStorePackage) {
				continue
			}
			if err := run(ctx, sub, index, invocation); err != nil {
				failures = append(failures, fmt.Errorf("integration sub-shard %d/%d: %w", sub.index+1, sub.total, err))
			}
		}
	}
	err := runIntegrationSubShards(ctx, specs, func(runCtx context.Context, sub goTestShard) error {
		for index, invocation := range byShard[sub.index] {
			if slices.Contains(invocation.packages, goIntegrationStorePackage) {
				continue
			}
			if err := run(runCtx, sub, index, invocation); err != nil {
				return err
			}
		}
		return nil
	})
	return errors.Join(append(failures, err)...)
}

// runIntegrationSubShards runs every sub-shard concurrently, waits for all
// processes to finish so timing and flake receipts flush, and fails closed if
// any sub-shard exits non-zero.
func runIntegrationSubShards(
	ctx context.Context,
	specs []goTestShard,
	run func(context.Context, goTestShard) error,
) error {
	errs := make([]error, len(specs))
	var wg sync.WaitGroup
	for idx, spec := range specs {
		wg.Go(func() {
			if err := run(ctx, spec); err != nil {
				errs[idx] = fmt.Errorf("integration sub-shard %d/%d: %w", spec.index+1, spec.total, err)
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

func integrationPackageGroup(packagePath string) string {
	switch packagePath {
	case compozyModulePath + "internal/daemon":
		return "daemon"
	case goSplitTestPackage, goIntegrationStorePackage:
		return "globaldb"
	default:
		return "other"
	}
}

func goIntegrationTestSafetyArgs() []string {
	// The weekly audit retains full checkptr. Match the unit lane's modernc-only
	// exception here; race detection and checks in our own code stay enabled.
	return goTestSafetyArgs(false, false)
}

func isDedicatedIntegrationSplitPackage(packagePath string) bool {
	switch packagePath {
	case compozyModulePath + "internal/daemon",
		goSplitTestPackage,
		goIntegrationStorePackage,
		goIntegrationCloudAPIPackage:
		return true
	default:
		return false
	}
}

func integrationTestWeight(packagePath, test string, testCount int, census *goTestCensus) float64 {
	key := packagePath + "#" + test
	if census != nil {
		if _, measured := census.SplitTests[key]; measured {
			return census.splitTestWeight(key)
		}
		if seconds, measured := census.Packages[packagePath]; measured {
			return max(seconds/float64(max(testCount, 1)), goTestCensusMinimumWeight)
		}
	}
	return census.splitTestWeight(key)
}

func integrationPackageWeight(packagePath string, packageTests []string, census *goTestCensus) float64 {
	if len(packageTests) == 0 {
		return goTestCensusMinimumWeight
	}
	var sum float64
	hasSplitWeight := false
	for _, test := range packageTests {
		if census != nil {
			if _, measured := census.SplitTests[packagePath+"#"+test]; measured {
				hasSplitWeight = true
			}
		}
		sum += integrationTestWeight(packagePath, test, len(packageTests), census)
	}
	if census != nil {
		if seconds, measured := census.Packages[packagePath]; measured {
			if !hasSplitWeight {
				return max(seconds, goTestCensusMinimumWeight)
			}
			return max(seconds, sum)
		}
	}
	return max(sum, goTestCensusMinimumWeight)
}

func shouldSplitIntegrationPackage(
	packagePath string,
	packageCount int,
	packageTests []string,
	packageWeight float64,
	totalWeight float64,
	shardTotal int,
) bool {
	if shardTotal <= 1 || len(packageTests) <= 1 {
		return false
	}
	if packageCount == 1 || isDedicatedIntegrationSplitPackage(packagePath) {
		return true
	}
	targetPerShard := totalWeight / float64(shardTotal)
	return packageWeight > targetPerShard*goIntegrationSplitShareThreshold
}

// Each group has its own LPT partition. Every invocation has an exact run list,
// including ordinary packages, so untagged tests cannot leak into this lane.
// Small and medium packages stay whole on a single shard to avoid compiling
// their test binaries redundantly across shards; dedicated heavy packages and
// packages exceeding half a shard target split at the test level.
func partitionIntegrationInvocations(
	packages []string,
	tests map[string][]string,
	census *goTestCensus,
	shard goTestShard,
) []goUnitTestInvocation {
	packages = slices.Clone(packages)
	slices.Sort(packages)
	packageWeights := make(map[string]float64, len(packages))
	totalWeight := 0.0
	for _, packagePath := range packages {
		if len(tests[packagePath]) == 0 {
			continue
		}
		weight := integrationPackageWeight(packagePath, tests[packagePath], census)
		packageWeights[packagePath] = weight
		totalWeight += weight
	}
	var wholeItems []goShardItem
	var splitLayers [][]goShardItem
	for _, packagePath := range packages {
		packageTests := tests[packagePath]
		if len(packageTests) == 0 {
			continue
		}
		if shouldSplitIntegrationPackage(
			packagePath,
			len(packageWeights),
			packageTests,
			packageWeights[packagePath],
			totalWeight,
			shard.total,
		) {
			pkgItems := make([]goShardItem, 0, len(packageTests))
			for _, test := range packageTests {
				pkgItems = append(pkgItems, goShardItem{
					name:      packagePath + "#" + test,
					weight:    integrationTestWeight(packagePath, test, len(packageTests), census),
					splitTest: true,
				})
			}
			splitLayers = append(splitLayers, pkgItems)
			continue
		}
		wholeItems = append(wholeItems, goShardItem{
			name:   packagePath,
			weight: packageWeights[packagePath],
		})
	}
	partitioned := partitionIntegrationShardItems(wholeItems, splitLayers, shard.total)
	return integrationShardInvocations(partitioned[shard.index], tests)
}

func integrationShardInvocations(items []goShardItem, tests map[string][]string) []goUnitTestInvocation {
	grouped := map[string][]string{}
	for _, item := range items {
		if item.splitTest {
			pkg, test, _ := strings.Cut(item.name, "#")
			grouped[pkg] = append(grouped[pkg], test)
			continue
		}
		grouped[item.name] = append(grouped[item.name], tests[item.name]...)
	}
	var names []string
	for name := range grouped {
		names = append(names, name)
	}
	slices.Sort(names)
	var result []goUnitTestInvocation
	for _, name := range names {
		selected := grouped[name]
		slices.Sort(selected)
		// The first signed webhook starts a real Loop under a ten-second HTTP
		// deadline. Keep its shard and parallel subtests, but give the suite a
		// separate process from the other Cloud labs and their SQLite allocator.
		if name == goIntegrationCloudAPIPackage && len(selected) > 1 {
			if i := slices.Index(selected, "TestDaemonHostedRoute"); i >= 0 {
				result = append(result, goUnitTestInvocation{packages: []string{name}, tests: []string{selected[i]}})
				selected = slices.Delete(selected, i, i+1)
			}
		}
		result = append(result, goUnitTestInvocation{packages: []string{name}, tests: selected})
	}
	return result
}

func partitionIntegrationShardItems(
	wholeItems []goShardItem,
	splitLayers [][]goShardItem,
	total int,
) [][]goShardItem {
	if (len(wholeItems) >= total && len(splitLayers) > 0) || (len(wholeItems) == 0 && len(splitLayers) > 1) {
		layers := make([][]goShardItem, 0, 1+len(splitLayers))
		if len(wholeItems) > 0 {
			layers = append(layers, wholeItems)
		}
		layers = append(layers, splitLayers...)
		return partitionLayeredGoShardItems(layers, total)
	}
	flat := make([]goShardItem, 0, len(wholeItems))
	flat = append(flat, wholeItems...)
	for _, layer := range splitLayers {
		flat = append(flat, layer...)
	}
	return partitionGoShardItems(flat, total)
}
