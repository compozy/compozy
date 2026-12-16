//go:build mage

package main

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
)

const (
	goIntegrationGroupEnvVar         = "COMPOZY_GO_INTEGRATION_GROUP"
	goIntegrationCloudAPIPackage     = compozyModulePath + "internal/cloud/api"
	goIntegrationStorePackage        = compozyModulePath + "internal/store"
	goIntegrationSplitShareThreshold = 0.5
)

// Integration selects only tests introduced by the integration build tag. Unit
// tests retain their race lane; the E2E plan owns runtime and credentialed tests.
func goIntegrationTestInvocations(ctx context.Context) ([]goUnitTestInvocation, error) {
	shard, enabled, err := parseGoTestShard(os.Getenv(goTestShardIndexEnvVar), os.Getenv(goTestShardTotalEnvVar))
	if err != nil {
		return nil, err
	}
	if !enabled {
		shard = goTestShard{total: 1}
	}
	group := os.Getenv(goIntegrationGroupEnvVar)
	if group != "" && group != "daemon" && group != "globaldb" && group != "other" {
		return nil, fmt.Errorf("unknown integration shard group %q", group)
	}
	tests, err := listIntegrationTests(ctx, group)
	if err != nil {
		return nil, err
	}
	census, err := loadGoTestCensus(goTestCensusPath)
	if err != nil {
		return nil, err
	}
	if census != nil {
		census = census.Integration
	}
	var packages []string
	for pkg := range tests {
		packages = append(packages, pkg)
	}
	invocations := partitionIntegrationInvocations(packages, tests, census, shard)
	fmt.Printf(
		"Go integration group %q shard %d/%d selected %d invocations\n",
		group, shard.index+1, shard.total, len(invocations),
	)
	return invocations, nil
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
	grouped := map[string][]string{}
	for _, item := range partitioned[shard.index] {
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
		slices.Sort(grouped[name])
		result = append(result, goUnitTestInvocation{packages: []string{name}, tests: grouped[name]})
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
