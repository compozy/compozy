//go:build mage

// Suite: Hermetic Go test lane policy
// Invariant: Unit and integration shards partition each lane's packages and split tests exactly once
// under the duration-weighted (census) assignment; the SDK module remains a separate, single CI lane.
// Boundary IN: Integration matrix, Mage selection, census weights, concurrency, and environment scrubbing.
// Boundary OUT: GitHub Actions runner orchestration in .github/workflows/ci.yml.

package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/compozy/compozy/internal/e2elane"
	"gopkg.in/yaml.v3"
)

func TestGoUnitTestPackageLimitFor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		effectiveCPU int
		parallelism  int
		want         int
	}{
		{name: "Should keep one group on four CPUs", effectiveCPU: 4, parallelism: 4, want: 1},
		{name: "Should keep one group on eight CPUs", effectiveCPU: 8, parallelism: 4, want: 1},
		{name: "Should use the partial second group on twelve CPUs", effectiveCPU: 12, parallelism: 4, want: 2},
		{name: "Should allow two groups on sixteen CPUs", effectiveCPU: 16, parallelism: 4, want: 2},
		{name: "Should allow four groups on thirty two CPUs", effectiveCPU: 32, parallelism: 4, want: 4},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := goUnitTestPackageLimitFor(tt.effectiveCPU, tt.parallelism); got != tt.want {
				t.Fatalf(
					"goUnitTestPackageLimitFor(%d, %d) = %d, want %d",
					tt.effectiveCPU,
					tt.parallelism,
					got,
					tt.want,
				)
			}
		})
	}
}

func TestGoTestSafetyArgs(t *testing.T) {
	t.Parallel()

	t.Run("Should limit disabled checkptr to the modernc dependency", func(t *testing.T) {
		t.Parallel()
		got, err := goUnitTestArgs(false, false, "2", "invalid-audit-setting")
		if err != nil {
			t.Fatal(err)
		}
		want := []string{"-race", "-gcflags=" + moderncCheckptrFlag, "-parallel=4", "-p", "2", "-timeout", "30m"}
		if !slices.Equal(got, want) {
			t.Fatalf("unit test arguments = %v, want %v", got, want)
		}
	})

	for _, tc := range []struct{ name, override, wantTimeout string }{
		{name: "Should serialize the uncached audit without disabling race or checkptr", wantTimeout: "75m"},
		{name: "Should override only the audit package deadline", override: " 1h20m ", wantTimeout: "1h20m"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := goUnitTestArgs(true, true, "1", tc.override)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"-race", "-parallel=1", "-count=1", "-p", "1", "-timeout", tc.wantTimeout}
			if !slices.Equal(got, want) {
				t.Fatalf("checkptr audit arguments = %v, want %v", got, want)
			}
		})
	}

	for _, timeout := range []string{"invalid", "0", "-1m"} {
		t.Run("Should reject audit timeout "+timeout, func(t *testing.T) {
			t.Parallel()
			_, err := goUnitTestArgs(true, true, "1", timeout)
			if err == nil || !strings.Contains(err.Error(), goCheckptrTimeoutEnvVar) {
				t.Fatalf("audit timeout %q error = %v, want error naming %s", timeout, err, goCheckptrTimeoutEnvVar)
			}
		})
	}

	t.Run("Should bypass the SDK result cache in the audit lane", func(t *testing.T) {
		t.Parallel()
		want := []string{"-race", "-parallel=4", "-count=1"}
		if got := goSDKTestFlags(true); !slices.Equal(got, want) {
			t.Fatalf("goSDKTestFlags(true) = %v, want %v", got, want)
		}
	})
}

func TestParseGoTestShard(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		indexRaw  string
		totalRaw  string
		want      goTestShard
		wantOn    bool
		wantError string
	}{
		{name: "Should disable sharding when both values are unset"},
		{
			name:     "Should parse a valid zero-based shard",
			indexRaw: "1",
			totalRaw: "2",
			want:     goTestShard{index: 1, total: 2},
			wantOn:   true,
		},
		{
			name:      "Should reject a missing shard total",
			indexRaw:  "0",
			wantError: "must be set together",
		},
		{
			name:      "Should reject a negative shard index",
			indexRaw:  "-1",
			totalRaw:  "2",
			wantError: "non-negative integer",
		},
		{
			name:      "Should reject a shard index outside the total",
			indexRaw:  "2",
			totalRaw:  "2",
			wantError: "must be less than",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, enabled, err := parseGoTestShard(tt.indexRaw, tt.totalRaw)
			if tt.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf(
						"parseGoTestShard(%q, %q) error = %v, want containing %q",
						tt.indexRaw,
						tt.totalRaw,
						err,
						tt.wantError,
					)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseGoTestShard(%q, %q) error = %v", tt.indexRaw, tt.totalRaw, err)
			}
			if enabled != tt.wantOn || got != tt.want {
				t.Fatalf(
					"parseGoTestShard(%q, %q) = (%+v, %t), want (%+v, %t)",
					tt.indexRaw,
					tt.totalRaw,
					got,
					enabled,
					tt.want,
					tt.wantOn,
				)
			}
		})
	}
}

func TestShouldRunSDKGoTests(t *testing.T) {
	t.Parallel()

	t.Run("Should run the SDK once in an unsharded local lane", func(t *testing.T) {
		t.Parallel()
		runSDK, err := shouldRunSDKGoTests("", "")
		if err != nil {
			t.Fatalf("shouldRunSDKGoTests() error = %v", err)
		}
		if !runSDK {
			t.Fatal("unsharded unit lane must retain SDK coverage")
		}
	})

	t.Run("Should leave the SDK to its dedicated CI job for every shard", func(t *testing.T) {
		t.Parallel()
		for index := range 3 {
			runSDK, err := shouldRunSDKGoTests(strconv.Itoa(index), "3")
			if err != nil {
				t.Fatalf("shouldRunSDKGoTests(%d, 3) error = %v", index, err)
			}
			if runSDK {
				t.Fatalf("shard %d unexpectedly selected the SDK suite", index)
			}
		}
	})
}

func TestIntegrationPackageShardsCoverEveryTestOnce(t *testing.T) {
	t.Parallel()
	for packagePath, total := range map[string]int{
		compozyModulePath + "internal/daemon": 5,
		goIntegrationStorePackage:             6,
	} {
		t.Run(packagePath, func(t *testing.T) {
			tests := []string{"TestAlpha", "TestBeta", "TestGamma", "TestDelta", "TestEpsilon", "TestZeta", "TestEta"}
			assigned := []string{}
			for index := range total {
				invocations, err := shardGoPackageTestInvocations(
					[]string{packagePath},
					packagePath,
					tests,
					nil,
					goTestShard{index: index, total: total},
				)
				if err != nil {
					t.Fatal(err)
				}
				for _, invocation := range invocations {
					if !slices.Equal(invocation.packages, []string{packagePath}) || len(invocation.tests) == 0 {
						t.Fatalf("unbounded split invocation: %+v", invocation)
					}
					assigned = append(assigned, invocation.tests...)
				}
			}
			slices.Sort(assigned)
			slices.Sort(tests)
			if !slices.Equal(assigned, tests) {
				t.Fatalf("integration assignments = %v, want exactly %v", assigned, tests)
			}
		})
	}
}

func TestShardGoUnitTestInvocations(t *testing.T) {
	t.Parallel()

	collectAssignments := func(
		t *testing.T,
		packages []string,
		splitTests []string,
		census *goTestCensus,
		total int,
	) []string {
		t.Helper()
		assigned := make([]string, 0, len(packages)+len(splitTests)-1)
		for shardIndex := range total {
			invocations, err := shardGoUnitTestInvocations(
				packages,
				splitTests,
				census,
				goTestShard{index: shardIndex, total: total},
			)
			if err != nil {
				t.Fatalf("shardGoUnitTestInvocations() for shard %d: %v", shardIndex, err)
			}
			for _, invocation := range invocations {
				if slices.Equal(invocation.packages, []string{goSplitTestPackage}) {
					if len(invocation.tests) == 0 {
						t.Fatalf("split invocation without selected tests: %+v", invocation)
					}
					for _, testName := range invocation.tests {
						assigned = append(assigned, "test:"+testName)
					}
					continue
				}
				if len(invocation.tests) != 0 {
					t.Fatalf("regular package invocation unexpectedly selected tests: %+v", invocation)
				}
				for _, packagePath := range invocation.packages {
					assigned = append(assigned, "package:"+packagePath)
				}
			}
		}
		slices.Sort(assigned)
		return assigned
	}

	t.Run("Should assign every package and split-package test to exactly one shard", func(t *testing.T) {
		t.Parallel()
		packages := []string{
			"package/d",
			goSplitTestPackage,
			"package/a",
			"package/c",
			"package/b",
		}
		splitTests := []string{"TestDelta", "TestAlpha", "TestCharlie", "TestBravo"}
		assigned := collectAssignments(t, packages, splitTests, nil, 3)
		want := []string{
			"package:package/a",
			"package:package/b",
			"package:package/c",
			"package:package/d",
			"test:TestAlpha",
			"test:TestBravo",
			"test:TestCharlie",
			"test:TestDelta",
		}
		if !slices.Equal(assigned, want) {
			t.Fatalf("assignments across shards = %v, want %v", assigned, want)
		}
	})

	t.Run("Should separate the heaviest packages across shards", func(t *testing.T) {
		t.Parallel()
		census := &goTestCensus{
			DefaultPackageSeconds:   1,
			DefaultSplitTestSeconds: 1,
			Packages: map[string]float64{
				"package/heavy-one": 100,
				"package/heavy-two": 90,
			},
		}
		packages := []string{"package/heavy-one", "package/heavy-two", "package/light", goSplitTestPackage}
		splitTests := []string{"TestOnly"}

		shardOfHeavy := make(map[string]int, 2)
		for shardIndex := range 2 {
			invocations, err := shardGoUnitTestInvocations(
				packages,
				splitTests,
				census,
				goTestShard{index: shardIndex, total: 2},
			)
			if err != nil {
				t.Fatalf("shardGoUnitTestInvocations() for shard %d: %v", shardIndex, err)
			}
			for _, invocation := range invocations {
				for _, packagePath := range invocation.packages {
					if strings.HasPrefix(packagePath, "package/heavy-") {
						shardOfHeavy[packagePath] = shardIndex
					}
				}
			}
		}
		if len(shardOfHeavy) != 2 || shardOfHeavy["package/heavy-one"] == shardOfHeavy["package/heavy-two"] {
			t.Fatalf("heavy packages share shard assignment: %v", shardOfHeavy)
		}
	})

	t.Run("Should omit the split invocation for a shard that draws no split tests", func(t *testing.T) {
		t.Parallel()
		packages := []string{"package/a", "package/b", goSplitTestPackage}
		splitTests := []string{"TestOnly"}

		splitInvocations := 0
		assigned := collectAssignments(t, packages, splitTests, nil, 2)
		for shardIndex := range 2 {
			invocations, err := shardGoUnitTestInvocations(
				packages,
				splitTests,
				nil,
				goTestShard{index: shardIndex, total: 2},
			)
			if err != nil {
				t.Fatalf("shardGoUnitTestInvocations() for shard %d: %v", shardIndex, err)
			}
			for _, invocation := range invocations {
				if len(invocation.tests) > 0 {
					splitInvocations++
				}
			}
		}
		if splitInvocations != 1 {
			t.Fatalf("split invocations across shards = %d, want exactly 1", splitInvocations)
		}
		want := []string{"package:package/a", "package:package/b", "test:TestOnly"}
		if !slices.Equal(assigned, want) {
			t.Fatalf("assignments across shards = %v, want %v", assigned, want)
		}
	})
}

func TestGoListPackagePaths(t *testing.T) {
	t.Parallel()

	t.Run("Should exclude Go download diagnostics from package selection", func(t *testing.T) {
		t.Parallel()
		cmd := exec.CommandContext(
			t.Context(),
			"sh",
			"-c",
			"printf 'example.com/first\\nexample.com/second\\n'; printf 'go: downloading example.com/module v1.2.3\\n' >&2",
		)
		got, err := goListPackagePaths(cmd)
		if err != nil {
			t.Fatalf("goListPackagePaths() error = %v", err)
		}
		want := []string{"example.com/first", "example.com/second"}
		if !slices.Equal(got, want) {
			t.Fatalf("goListPackagePaths() = %v, want %v", got, want)
		}
	})
}

func TestHermeticGoTestEnvFromBase(t *testing.T) {
	t.Parallel()

	t.Run("Should scrub ambient runtime-state vars and keep everything else", func(t *testing.T) {
		t.Parallel()
		base := []string{
			"COMPOZY_HOME=/tmp/stale-qa-lab/runtime",
			"COMPOZY_HTTP_PORT=54321",
			"COMPOZY_TEST_DAEMON_BIN=/tmp/daemon",
			"COMPOZY_LIVE_DISCOVERY_HELPER=/tmp/helper",
			"PROVIDER_HOME=/tmp/stale-provider",
			"PATH=/usr/bin",
		}
		var log bytes.Buffer
		got := hermeticGoTestEnvFromBase(base, nil, &log)
		for _, banned := range []string{"COMPOZY_HOME=/tmp/stale-qa-lab/runtime", "COMPOZY_HTTP_PORT=54321", "PROVIDER_HOME=/tmp/stale-provider"} {
			if slices.Contains(got, banned) {
				t.Fatalf("hermeticGoTestEnvFromBase() kept ambient %q; env = %v", banned, got)
			}
		}
		for _, kept := range []string{"COMPOZY_TEST_DAEMON_BIN=/tmp/daemon", "COMPOZY_LIVE_DISCOVERY_HELPER=/tmp/helper", "PATH=/usr/bin"} {
			if !slices.Contains(got, kept) {
				t.Fatalf("hermeticGoTestEnvFromBase() dropped %q; env = %v", kept, got)
			}
		}
		if !bytes.Contains(log.Bytes(), []byte("COMPOZY_HOME")) {
			t.Fatalf("scrub note missing dropped var name; log = %q", log.String())
		}
	})

	t.Run("Should let explicit lane overrides win over the scrub", func(t *testing.T) {
		t.Parallel()
		base := []string{"COMPOZY_WEB_DIST_DIR=/tmp/stale-dist"}
		got := hermeticGoTestEnvFromBase(
			base,
			map[string]string{"COMPOZY_WEB_DIST_DIR": "/lane/dist", "CGO_ENABLED": "1"},
			nil,
		)
		if !slices.Contains(got, "COMPOZY_WEB_DIST_DIR=/lane/dist") {
			t.Fatalf("lane override missing; env = %v", got)
		}
		if !slices.Contains(got, "CGO_ENABLED=1") {
			t.Fatalf("added override missing; env = %v", got)
		}
		if slices.Contains(got, "COMPOZY_WEB_DIST_DIR=/tmp/stale-dist") {
			t.Fatalf("stale ambient value survived; env = %v", got)
		}
	})
}

// not parallel: t.Setenv mutates the process environment for the command environment.
func TestRaceEnabledCommandEnv(t *testing.T) {
	t.Setenv("CGO_ENABLED", "0")

	t.Run("Should force cgo for race-enabled commands", func(t *testing.T) {
		env := raceEnabledCommandEnv(nil)
		if !slices.Contains(env, "CGO_ENABLED=1") {
			t.Fatalf("raceEnabledCommandEnv() = %v, want CGO_ENABLED=1", env)
		}
		if slices.Contains(env, "CGO_ENABLED=0") {
			t.Fatalf("raceEnabledCommandEnv() retained disabled cgo: %v", env)
		}
	})
}

func TestMergeEnvOverrides(t *testing.T) {
	t.Parallel()

	t.Run("Should replace existing entries and append new ones", func(t *testing.T) {
		t.Parallel()
		got := mergeEnvOverrides([]string{"A=1", "B=2"}, map[string]string{"B": "3", "C": "4"})
		for _, want := range []string{"A=1", "B=3", "C=4"} {
			if !slices.Contains(got, want) {
				t.Fatalf("mergeEnvOverrides() = %v, want to contain %q", got, want)
			}
		}
		if slices.Contains(got, "B=2") {
			t.Fatalf("mergeEnvOverrides() kept stale entry; got %v", got)
		}
	})

	t.Run("Should return a copy when no overrides are given", func(t *testing.T) {
		t.Parallel()
		base := []string{"A=1"}
		got := mergeEnvOverrides(base, nil)
		if len(got) != 1 || got[0] != "A=1" {
			t.Fatalf("mergeEnvOverrides() = %v, want [A=1]", got)
		}
	})
}

func TestGlobalDBIntegrationConcurrency(t *testing.T) {
	t.Parallel()
	t.Run("Should retain race checks and four parallel tests with the modernc exception", func(t *testing.T) {
		t.Parallel()
		want := []string{"-race", "-gcflags=" + moderncCheckptrFlag, "-parallel=4"}
		if got := goIntegrationTestSafetyArgs(); !slices.Equal(got, want) {
			t.Fatalf("safety args = %v, want %v", got, want)
		}
	})
}

func TestIntegrationUnifiedPartition(t *testing.T) {
	t.Parallel()
	t.Run("Should distribute slow daemon tests across all five workflow shards exactly once", func(t *testing.T) {
		t.Parallel()
		data, err := os.ReadFile(filepath.Join("..", ".github", "workflows", "go-integration.yml"))
		if err != nil {
			t.Fatal(err)
		}
		type matrixEntry struct {
			Group string
			Index *int `yaml:"shard_index"`
			Total int  `yaml:"shard_total"`
		}
		var workflow struct {
			Jobs map[string]struct {
				Strategy struct {
					Matrix struct {
						Include []matrixEntry
					}
				}
			}
		}
		if err := yaml.Unmarshal(data, &workflow); err != nil {
			t.Fatal(err)
		}

		const pkg = compozyModulePath + "internal/daemon"
		const total = 5
		// With uniform weights, the first and last tests would share a shard.
		tests := map[string][]string{pkg: {
			"TestBoot", "TestCredentials", "TestHealth", "TestLoop", "TestReceipt", "TestRestart",
		}}
		census := &goTestCensus{
			DefaultSplitTestSeconds: 1,
			SplitTests: map[string]float64{
				pkg + "#TestBoot":        161,
				pkg + "#TestCredentials": 105,
				pkg + "#TestLoop":        233,
				pkg + "#TestReceipt":     138,
				pkg + "#TestRestart":     195,
			},
		}
		var assigned []string
		for _, row := range workflow.Jobs["integration"].Strategy.Matrix.Include {
			if row.Group != "daemon" {
				continue
			}
			if row.Index == nil || *row.Index < 0 || *row.Index >= total || row.Total != total {
				t.Fatalf("invalid daemon shard: %+v", row)
			}
			shard := goTestShard{index: *row.Index, total: row.Total}
			invocations := goIntegrationTestInvocationsForShard(row.Group, shard, tests, census)
			if len(invocations) != 1 || !slices.Equal(invocations[0].packages, []string{pkg}) {
				t.Fatalf("daemon shard %d invocations = %+v", shard.index, invocations)
			}
			selected := invocations[0].tests
			slow := 0
			for _, name := range selected {
				if _, measured := census.SplitTests[pkg+"#"+name]; measured {
					slow++
				}
			}
			if slow != 1 {
				t.Fatalf("daemon shard %d selected %v, want one slow test", shard.index, selected)
			}
			assigned = append(assigned, selected...)
		}
		slices.Sort(assigned)
		slices.Sort(tests[pkg])
		if !slices.Equal(assigned, tests[pkg]) {
			t.Fatalf("daemon assignments = %v, want exactly %v", assigned, tests[pkg])
		}
	})
	t.Run("Should cover every qualified test once with bounded package invocations", func(t *testing.T) {
		t.Parallel()
		tests := map[string][]string{
			"daemon":  {"TestSame", "TestOther"},
			"store":   {"TestSame", "TestOther"},
			"regular": {"TestRegular"},
		}
		census := &goTestCensus{
			DefaultPackageSeconds: 1, DefaultSplitTestSeconds: 1,
			Packages:   map[string]float64{"regular": 18},
			SplitTests: map[string]float64{"daemon#TestSame": 20, "store#TestSame": 19},
		}
		seen := map[string]int{}
		for index := range 2 {
			weight := 0.0
			for _, invocation := range partitionIntegrationInvocations(
				[]string{"daemon", "store", "regular"},
				tests, census, goTestShard{index: index, total: 2},
			) {
				if len(invocation.packages) != 1 || len(invocation.tests) == 0 {
					t.Fatalf("unbounded invocation: %+v", invocation)
				}
				for _, test := range invocation.tests {
					key := invocation.packages[0] + "#" + test
					seen[key]++
					if invocation.packages[0] == "regular" {
						weight += 18
					} else {
						weight += census.splitTestWeight(key)
					}
				}
			}
			if weight > 37 {
				t.Fatalf("shard %d load = %v, want at most 37", index, weight)
			}
		}
		for pkg, names := range tests {
			for _, test := range names {
				if seen[pkg+"#"+test] != 1 {
					t.Fatalf("coverage = %v", seen)
				}
			}
		}
	})
	t.Run("Should isolate the timed hosted route and retain exact coverage", func(t *testing.T) {
		t.Parallel()
		const hosted = "TestDaemonHostedRoute"
		for _, count := range []int{1, 3} {
			tests := map[string][]string{
				goIntegrationCloudAPIPackage: {
					"TestDaemonSSHSetup",
					hosted,
					"TestDaemonRemoteApprovalDecisions",
					"TestCloudBilling",
				},
				"regular": {hosted, "TestCloudBilling"},
			}
			packages := []string{goIntegrationCloudAPIPackage, "regular"}
			census := &goTestCensus{DefaultSplitTestSeconds: 10, Packages: map[string]float64{"regular": 1}}
			seen := map[string]int{}
			for index := range count {
				invocations := partitionIntegrationInvocations(
					packages,
					tests,
					census,
					goTestShard{index: index, total: count},
				)
				for _, inv := range invocations {
					if len(inv.packages) != 1 || len(inv.tests) == 0 {
						t.Fatalf("unbounded invocation = %+v", inv)
					}
					pkg := inv.packages[0]
					if slices.Contains(inv.tests, hosted) {
						if pkg == goIntegrationCloudAPIPackage && len(inv.tests) != 1 {
							t.Errorf("hosted route shares a process with %v", inv.tests)
						}
						if pkg == "regular" && len(inv.tests) != 2 {
							t.Errorf("split unrelated package: %v", inv.tests)
						}
					}
					for _, test := range inv.tests {
						seen[pkg+"#"+test]++
					}
				}
			}
			for pkg, names := range tests {
				for _, name := range names {
					if n := seen[pkg+"#"+name]; n != 1 {
						t.Errorf("%s#%s selected %d times on %d shards", pkg, name, n, count)
					}
				}
			}
		}
	})
	t.Run("Should reserve heavy packages for their dedicated groups", func(t *testing.T) {
		t.Parallel()
		for pkg, want := range map[string]string{
			compozyModulePath + "internal/daemon":  "daemon",
			goSplitTestPackage:                     "globaldb",
			goIntegrationStorePackage:              "globaldb",
			compozyModulePath + "internal/session": "other",
		} {
			if got := integrationPackageGroup(pkg); got != want {
				t.Fatalf("group(%s) = %s, want %s", pkg, got, want)
			}
		}
	})
	t.Run("Should keep small other-group packages whole on one shard while splitting cloud api", func(t *testing.T) {
		t.Parallel()
		cloudPkg := goIntegrationCloudAPIPackage
		smallPkgs := []string{
			compozyModulePath + "cmd/compozy-cloud",
			compozyModulePath + "internal/api/core",
			compozyModulePath + "internal/cli",
			compozyModulePath + "internal/config",
		}
		tests := map[string][]string{
			cloudPkg: {"TestCloudA", "TestCloudB", "TestCloudC", "TestCloudD", "TestCloudE", "TestCloudF"},
		}
		packages := []string{cloudPkg}
		for _, pkg := range smallPkgs {
			packages = append(packages, pkg)
			tests[pkg] = []string{"TestOne", "TestTwo", "TestThree"}
		}
		census := &goTestCensus{
			DefaultPackageSeconds:   5,
			DefaultSplitTestSeconds: 5,
			Packages: map[string]float64{
				compozyModulePath + "cmd/compozy-cloud": 12,
				compozyModulePath + "internal/api/core": 11,
				compozyModulePath + "internal/cli":      57,
				compozyModulePath + "internal/config":   3,
			},
			SplitTests: map[string]float64{
				cloudPkg + "#TestCloudA": 210,
				cloudPkg + "#TestCloudB": 160,
				cloudPkg + "#TestCloudC": 105,
				cloudPkg + "#TestCloudD": 95,
				cloudPkg + "#TestCloudE": 90,
				cloudPkg + "#TestCloudF": 80,
			},
		}
		seenTests := map[string]int{}
		packageShards := map[string]int{}
		for index := range 3 {
			for _, invocation := range partitionIntegrationInvocations(
				packages,
				tests,
				census,
				goTestShard{index: index, total: 3},
			) {
				if len(invocation.packages) != 1 || len(invocation.tests) == 0 {
					t.Fatalf("unbounded invocation on shard %d: %+v", index, invocation)
				}
				pkg := invocation.packages[0]
				packageShards[pkg]++
				for _, test := range invocation.tests {
					seenTests[pkg+"#"+test]++
				}
			}
		}
		for pkg, names := range tests {
			for _, test := range names {
				if seenTests[pkg+"#"+test] != 1 {
					t.Fatalf("test %s#%s executed %d times across shards, want 1", pkg, test, seenTests[pkg+"#"+test])
				}
			}
		}
		for _, pkg := range smallPkgs {
			if packageShards[pkg] != 1 {
				t.Fatalf("small package %s assigned to %d shards, want 1 whole-package shard", pkg, packageShards[pkg])
			}
		}
		if packageShards[cloudPkg] != 3 {
			t.Fatalf("cloud api package assigned to %d shards, want split across all 3", packageShards[cloudPkg])
		}
	})
	t.Run("Should keep single-package groups split across shards by weight", func(t *testing.T) {
		t.Parallel()
		tests := map[string][]string{
			goSplitTestPackage: {"TestHeavyA", "TestHeavyB", "TestHeavyC", "TestLight"},
		}
		census := &goTestCensus{
			DefaultPackageSeconds:   1,
			DefaultSplitTestSeconds: 1,
			SplitTests: map[string]float64{
				goSplitTestPackage + "#TestHeavyA": 300,
				goSplitTestPackage + "#TestHeavyB": 140,
				goSplitTestPackage + "#TestHeavyC": 130,
				goSplitTestPackage + "#TestLight":  20,
			},
		}
		seen := map[string]int{}
		for index := range 2 {
			invocations := partitionIntegrationInvocations(
				[]string{goSplitTestPackage},
				tests,
				census,
				goTestShard{index: index, total: 2},
			)
			if len(invocations) != 1 {
				t.Fatalf("shard %d invocations = %d, want 1", index, len(invocations))
			}
			load := 0.0
			for _, test := range invocations[0].tests {
				seen[test]++
				load += census.splitTestWeight(goSplitTestPackage + "#" + test)
			}
			if load > 310 {
				t.Fatalf("shard %d load = %v, want balanced load <= 310", index, load)
			}
		}
		if len(seen) != 4 {
			t.Fatalf("globaldb shard coverage = %v, want all 4 tests", seen)
		}
	})
	t.Run(
		"Should omit -p for single-package integration invocations and keep it for multi-package ones",
		func(t *testing.T) {
			t.Parallel()
			single := goIntegrationInvocationArgs("", 0, goUnitTestInvocation{
				packages: []string{compozyModulePath + "internal/cli"},
				tests:    []string{"TestCLI"},
			}, "1")
			if slices.Contains(single, "-p") {
				t.Fatalf("single-package integration args should not throttle compilation with -p: %v", single)
			}
			if !slices.Contains(single, "-parallel=4") || !slices.Contains(single, "integration") {
				t.Fatalf("single-package integration args missing safety/tag flags: %v", single)
			}
			multi := goIntegrationInvocationArgs("", 0, goUnitTestInvocation{
				packages: []string{compozyModulePath + "internal/cli", compozyModulePath + "internal/config"},
			}, "2")
			idx := slices.Index(multi, "-p")
			if idx < 0 || idx+1 >= len(multi) || multi[idx+1] != "2" {
				t.Fatalf("multi-package integration args missing -p 2: %v", multi)
			}
		},
	)
	t.Run(
		"Should make selective split decisions independent of package slice order",
		func(t *testing.T) {
			t.Parallel()
			tests := map[string][]string{
				"pkg/v": {"TestOne", "TestTwo"},
				"pkg/a": {"TestOnly"},
				"pkg/b": {"TestOnly"},
				"pkg/c": {"TestOnly"},
			}
			census := &goTestCensus{
				DefaultPackageSeconds:   1,
				DefaultSplitTestSeconds: 1,
				Packages: map[string]float64{
					"pkg/v": 1.0,
					"pkg/a": 0.1,
					"pkg/b": 0.1,
					"pkg/c": 4.8,
				},
			}
			orderA := []string{"pkg/v", "pkg/a", "pkg/b", "pkg/c"}
			orderB := []string{"pkg/v", "pkg/c", "pkg/a", "pkg/b"}
			orderASnapshot := slices.Clone(orderA)
			orderBSnapshot := slices.Clone(orderB)
			seen := map[string]int{}
			for index := range 3 {
				invA := partitionIntegrationInvocations(orderA, tests, census, goTestShard{index: index, total: 3})
				invB := partitionIntegrationInvocations(orderB, tests, census, goTestShard{index: index, total: 3})
				if !slices.EqualFunc(invA, invB, func(left, right goUnitTestInvocation) bool {
					return slices.Equal(left.packages, right.packages) && slices.Equal(left.tests, right.tests)
				}) {
					t.Fatalf("shard %d diverged across package orders: %+v vs %+v", index, invA, invB)
				}
				for _, invocation := range invA {
					for _, test := range invocation.tests {
						seen[invocation.packages[0]+"#"+test]++
					}
				}
			}
			if !slices.Equal(orderA, orderASnapshot) || !slices.Equal(orderB, orderBSnapshot) {
				t.Fatalf("partitionIntegrationInvocations mutated input package slice")
			}
			for pkg, names := range tests {
				for _, test := range names {
					if seen[pkg+"#"+test] != 1 {
						t.Fatalf("test %s#%s executed %d times across shards, want 1", pkg, test, seen[pkg+"#"+test])
					}
				}
			}
		},
	)
}

// Invariant: integration selection runs tagged-only tests, including external
// packages, and delegates E2E functions to the canonical E2E plan. Owner: Mage.
func TestIntegrationTagDiscovery(t *testing.T) {
	t.Parallel()
	t.Run("Should exclude unit and E2E tests while preserving tagged internal and external tests", func(t *testing.T) {
		t.Parallel()
		root := t.TempDir()
		writeTestFile(t, root, "unit_test.go", "package daemon\nimport \"testing\"\nfunc TestUnit(t *testing.T) {}\n")
		writeTestFile(t, root, "tagged_test.go", `//go:build integration && !windows

package daemon
import "testing"
func TestContract(t *testing.T) {}
func TestDaemonE2EContract(t *testing.T) {}
func TestDaemonNightlyE2ECredentials(t *testing.T) {}
`)
		writeTestFile(t, root, "external_integration_test.go", `//go:build integration

package daemon_test
import test "testing"
func TestExternal(t *test.T) {}
`)
		plan, err := e2elane.PlanForLane(e2elane.LaneNightly)
		if err != nil {
			t.Fatal(err)
		}
		tagged := goTestPackageFiles{
			Dir: root, ImportPath: compozyModulePath + "internal/daemon",
			TestGoFiles:  []string{"unit_test.go", "tagged_test.go"},
			XTestGoFiles: []string{"external_integration_test.go"},
		}
		unit := goTestPackageFiles{Dir: root, TestGoFiles: []string{"unit_test.go"}}
		got, err := integrationTestsInFiles(tagged, unit, plan.GoSuites)
		if err != nil {
			t.Fatal(err)
		}
		if want := []string{
			"TestContract",
			"TestDaemonNightlyE2ECredentials",
			"TestExternal",
		}; !slices.Equal(
			got,
			want,
		) {
			t.Fatalf("tests = %v, want %v", got, want)
		}
		// Missing/invalid tagged sources fail discovery instead of silently skipping coverage.
		tagged.TestGoFiles = []string{"missing_integration_test.go"}
		if _, err := integrationTestsInFiles(tagged, unit, plan.GoSuites); err == nil ||
			!strings.Contains(err.Error(), "missing_integration_test.go") {
			t.Fatalf("missing source error = %v, want missing_integration_test.go", err)
		}
	})
	t.Run("Should retain transport and harness E2E ownership in the runtime lane", func(t *testing.T) {
		t.Parallel()
		plan, err := e2elane.PlanForLane(e2elane.LaneRuntime)
		if err != nil {
			t.Fatal(err)
		}
		for _, suite := range plan.GoSuites {
			for _, pkg := range suite.Packages {
				test := strings.TrimPrefix(suite.Run, "^") + "Contract"
				owned, err := e2eOwnsGoTest(plan.GoSuites, compozyModulePath+strings.TrimPrefix(pkg, "./"), test)
				if err != nil || !owned {
					t.Fatalf("E2E ownership for %s/%s = %v, %v", pkg, test, owned, err)
				}
			}
		}
	})
}

func TestGoTestMultiPackageUnitShardCompleteness(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should partition regular packages and all three unit split packages exactly once across five shards",
		func(t *testing.T) {
			t.Parallel()
			packages := []string{
				"github.com/compozy/compozy/internal/acp",
				"github.com/compozy/compozy/internal/cli",
				goUnitSplitDaemonPkg,
				goUnitSplitSessionPkg,
				goSplitTestPackage,
			}
			splitTests := map[string][]string{
				goUnitSplitDaemonPkg:  {"TestDaemonA", "TestDaemonB", "TestDaemonC", "TestDaemonD", "TestDaemonE"},
				goUnitSplitSessionPkg: {"TestSessionA", "TestSessionB", "TestSessionC", "TestSessionD", "TestSessionE"},
				goSplitTestPackage:    {"TestGlobalA", "TestGlobalB", "TestGlobalC", "TestGlobalD", "TestGlobalE"},
			}
			census := &goTestCensus{
				DefaultPackageSeconds:   5,
				DefaultSplitTestSeconds: 2,
				Packages: map[string]float64{
					"github.com/compozy/compozy/internal/acp": 80,
					"github.com/compozy/compozy/internal/cli": 75,
				},
				SplitTests: map[string]float64{
					goUnitSplitDaemonPkg + "#TestDaemonA":   120,
					goUnitSplitSessionPkg + "#TestSessionA": 130,
					"TestGlobalA":                           110,
				},
			}

			seenPackages := map[string]int{}
			seenTests := map[string]int{}
			for shardIndex := range 5 {
				invocations, err := shardGoMultiPackageUnitTestInvocations(
					packages,
					splitTests,
					census,
					goTestShard{index: shardIndex, total: 5},
				)
				if err != nil {
					t.Fatalf("shard %d/5 error = %v", shardIndex+1, err)
				}
				for _, inv := range invocations {
					if len(inv.tests) == 0 {
						for _, pkg := range inv.packages {
							if isGoUnitSplitPackage(pkg) {
								t.Fatalf("split package %s emitted without -run bounds on shard %d", pkg, shardIndex)
							}
							seenPackages[pkg]++
						}
						continue
					}
					if len(inv.packages) != 1 {
						t.Fatalf("bounded split invocation must target one package, got %+v", inv)
					}
					for _, testName := range inv.tests {
						seenTests[inv.packages[0]+"#"+testName]++
					}
				}
			}

			for _, pkg := range []string{
				"github.com/compozy/compozy/internal/acp",
				"github.com/compozy/compozy/internal/cli",
			} {
				if seenPackages[pkg] != 1 {
					t.Fatalf("regular package %s assigned %d times across 5 shards, want 1", pkg, seenPackages[pkg])
				}
			}
			for pkg, tests := range splitTests {
				for _, testName := range tests {
					key := pkg + "#" + testName
					if seenTests[key] != 1 {
						t.Fatalf("split test %s assigned %d times across 5 shards, want 1", key, seenTests[key])
					}
				}
			}
		},
	)
}

func TestIntegrationGlobalDBSixShardCompleteness(t *testing.T) {
	t.Parallel()

	t.Run("Should partition globaldb and store integration suites exactly once across six shards", func(t *testing.T) {
		t.Parallel()
		tests := map[string][]string{
			goSplitTestPackage: {
				"TestMigA",
				"TestMigB",
				"TestMigC",
				"TestMigD",
				"TestMigE",
				"TestMigF",
				"TestMigG",
			},
			goIntegrationStorePackage: {"TestStreamA", "TestStreamB", "TestStreamC", "TestStreamD", "TestStreamE"},
		}
		census := &goTestCensus{
			DefaultPackageSeconds:   10,
			DefaultSplitTestSeconds: 20,
			SplitTests: map[string]float64{
				goSplitTestPackage + "#TestMigA":           250,
				goSplitTestPackage + "#TestMigB":           210,
				goIntegrationStorePackage + "#TestStreamA": 155,
				goIntegrationStorePackage + "#TestStreamB": 115,
			},
		}
		seen := map[string]int{}
		storeShards := 0
		for shardIndex := range 6 {
			for _, inv := range partitionIntegrationInvocations(
				[]string{goSplitTestPackage, goIntegrationStorePackage},
				tests,
				census,
				goTestShard{index: shardIndex, total: 6},
			) {
				if len(inv.packages) != 1 || len(inv.tests) == 0 {
					t.Fatalf("unbounded integration invocation on shard %d: %+v", shardIndex, inv)
				}
				if inv.packages[0] == goIntegrationStorePackage {
					storeShards++
				}
				for _, testName := range inv.tests {
					seen[inv.packages[0]+"#"+testName]++
				}
			}
		}
		if storeShards < 2 {
			t.Fatalf(
				"store integration package ran on only %d shard(s), want split across multiple shards",
				storeShards,
			)
		}
		for pkg, names := range tests {
			for _, testName := range names {
				key := pkg + "#" + testName
				if seen[key] != 1 {
					t.Fatalf("integration test %s executed %d times across 6 shards, want 1", key, seen[key])
				}
			}
		}
	})

	t.Run(
		"Should keep whole-package integration loads balanced despite parallel split-test inflation",
		func(t *testing.T) {
			t.Parallel()
			cloudPkg := goIntegrationCloudAPIPackage
			wholePkgs := []string{
				compozyModulePath + "cmd/compozy-codegen",
				compozyModulePath + "internal/api/core",
				compozyModulePath + "internal/api/httpapi",
				compozyModulePath + "internal/api/spec",
				compozyModulePath + "internal/cli",
				compozyModulePath + "internal/extension",
			}
			tests := map[string][]string{
				cloudPkg: {"TestCloud0", "TestCloud1", "TestCloud2", "TestCloud3", "TestCloud4", "TestCloud5"},
			}
			packages := []string{cloudPkg}
			for _, pkg := range wholePkgs {
				packages = append(packages, pkg)
				tests[pkg] = []string{"TestWholeA", "TestWholeB"}
			}
			// Simulate 6x parallel elapsed-sum inflation in cloud/api where one shard has
			// a 400s apparent gap in split-test sum that must not pull all heavy whole packages onto it.
			census := &goTestCensus{
				DefaultPackageSeconds:   5,
				DefaultSplitTestSeconds: 5,
				Packages: map[string]float64{
					compozyModulePath + "internal/api/httpapi": 230,
					compozyModulePath + "cmd/compozy-codegen":  181,
					compozyModulePath + "internal/api/spec":    158,
					compozyModulePath + "internal/cli":         143,
					compozyModulePath + "internal/extension":   110,
					compozyModulePath + "internal/api/core":    107,
				},
				SplitTests: map[string]float64{
					cloudPkg + "#TestCloud0": 900,
					cloudPkg + "#TestCloud1": 500,
					cloudPkg + "#TestCloud2": 480,
					cloudPkg + "#TestCloud3": 470,
					cloudPkg + "#TestCloud4": 460,
					cloudPkg + "#TestCloud5": 450,
				},
			}
			for shardIndex := range 3 {
				wholeLoad := 0.0
				for _, inv := range partitionIntegrationInvocations(
					packages,
					tests,
					census,
					goTestShard{index: shardIndex, total: 3},
				) {
					if inv.packages[0] != cloudPkg {
						wholeLoad += census.Packages[inv.packages[0]]
					}
				}
				// Total whole load = 929s across 3 shards (~310s ideal); flat LPT would dump >550s onto one shard.
				if wholeLoad > 360 {
					t.Fatalf(
						"shard %d whole-package load = %.1fs, want <= 360s (layered balance)",
						shardIndex,
						wholeLoad,
					)
				}
			}
		},
	)

	t.Run(
		"Should layer multi-split integration groups so store tests do not skew globaldb shards",
		func(t *testing.T) {
			t.Parallel()
			tests := map[string][]string{
				goSplitTestPackage: {
					"TestG0", "TestG1", "TestG2", "TestG3", "TestG4", "TestG5",
					"TestG6", "TestG7", "TestG8", "TestG9", "TestG10", "TestG11",
				},
				goIntegrationStorePackage: {"TestS0", "TestS1", "TestS2"},
			}
			census := &goTestCensus{
				DefaultPackageSeconds:   10,
				DefaultSplitTestSeconds: 10,
				SplitTests: map[string]float64{
					goSplitTestPackage + "#TestG0":        100,
					goSplitTestPackage + "#TestG1":        100,
					goSplitTestPackage + "#TestG2":        100,
					goSplitTestPackage + "#TestG3":        100,
					goSplitTestPackage + "#TestG4":        100,
					goSplitTestPackage + "#TestG5":        100,
					goSplitTestPackage + "#TestG6":        50,
					goSplitTestPackage + "#TestG7":        50,
					goSplitTestPackage + "#TestG8":        50,
					goSplitTestPackage + "#TestG9":        50,
					goSplitTestPackage + "#TestG10":       50,
					goSplitTestPackage + "#TestG11":       50,
					goIntegrationStorePackage + "#TestS0": 250,
					goIntegrationStorePackage + "#TestS1": 240,
					goIntegrationStorePackage + "#TestS2": 230,
				},
			}
			for shardIndex := range 6 {
				gdbLoad := 0.0
				for _, inv := range partitionIntegrationInvocations(
					[]string{goSplitTestPackage, goIntegrationStorePackage},
					tests,
					census,
					goTestShard{index: shardIndex, total: 6},
				) {
					if inv.packages[0] == goSplitTestPackage {
						for _, testName := range inv.tests {
							gdbLoad += census.SplitTests[goSplitTestPackage+"#"+testName]
						}
					}
				}
				// Layered LPT gives every shard 150s of globaldb instead of pushing 250s+ onto store-free shards.
				if gdbLoad != 150 {
					t.Fatalf(
						"shard %d globaldb load = %.1fs, want 150.0s (layered across 6 shards)",
						shardIndex,
						gdbLoad,
					)
				}
			}
		},
	)

	t.Run(
		"Should fail closed when any concurrent integration sub-shard fails and wait for all receipts",
		func(t *testing.T) {
			t.Parallel()
			if got, err := parseGoIntegrationProcesses(""); err != nil || got != 1 {
				t.Fatalf("parseGoIntegrationProcesses(\"\") = (%d, %v), want (1, nil)", got, err)
			}
			if got, err := parseGoIntegrationProcesses("2"); err != nil || got != 2 {
				t.Fatalf("parseGoIntegrationProcesses(\"2\") = (%d, %v), want (2, nil)", got, err)
			}
			for _, bad := range []string{"0", "-1", "two"} {
				t.Run("Should reject invalid process count "+bad, func(t *testing.T) {
					t.Parallel()
					_, err := parseGoIntegrationProcesses(bad)
					if err == nil ||
						!strings.Contains(err.Error(), goIntegrationProcessesEnvVar) ||
						!strings.Contains(err.Error(), bad) {
						t.Fatalf(
							"parseGoIntegrationProcesses(%q) error = %v, want %s and %q",
							bad, err, goIntegrationProcessesEnvVar, bad,
						)
					}
				})
			}

			specs := integrationSubShardSpecs(goTestShard{index: 1, total: 6}, 2)
			wantSpecs := []goTestShard{{index: 1, total: 12}, {index: 7, total: 12}}
			if !slices.Equal(specs, wantSpecs) {
				t.Fatalf("integrationSubShardSpecs = %+v, want %+v", specs, wantSpecs)
			}

			for _, tc := range []struct {
				name        string
				failIndex   int
				wantSubstrs []string
			}{
				{
					name:        "Should fail closed when first sub-shard fails",
					failIndex:   1,
					wantSubstrs: []string{"sub-shard 2/12", "boom"},
				},
				{
					name:        "Should fail closed when second sub-shard fails",
					failIndex:   7,
					wantSubstrs: []string{"sub-shard 8/12", "boom"},
				},
				{
					name:        "Should join errors when both sub-shards fail",
					failIndex:   -1,
					wantSubstrs: []string{"sub-shard 2/12", "sub-shard 8/12", "boom"},
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					var ran atomic.Int32
					err := runIntegrationSubShards(t.Context(), specs, func(_ context.Context, sub goTestShard) error {
						ran.Add(1)
						if tc.failIndex == -1 || sub.index == tc.failIndex {
							return errors.New("boom")
						}
						return nil
					})
					if ran.Load() != 2 {
						t.Fatalf("ran %d sub-shards, want 2", ran.Load())
					}
					for _, substr := range tc.wantSubstrs {
						if err == nil || !strings.Contains(err.Error(), substr) {
							t.Fatalf("err = %v, want substring %q", err, substr)
						}
					}
				})
			}
			t.Run(
				"Should launch sub-shards concurrently and wait for all to complete before returning",
				func(t *testing.T) {
					t.Parallel()
					entered := make(chan int, 2)
					release := make(chan struct{})
					var completed atomic.Int32
					done := make(chan error, 1)
					runSub := func(ctx context.Context, sub goTestShard) error {
						entered <- sub.index
						select {
						case <-release:
						case <-ctx.Done():
							return ctx.Err()
						}
						completed.Add(1)
						return nil
					}
					go func() {
						done <- runIntegrationSubShards(t.Context(), specs, runSub)
					}()
					for range 2 {
						select {
						case <-entered:
						case <-t.Context().Done():
							t.Fatalf("sub-shards did not start concurrently: %v", t.Context().Err())
						}
					}
					select {
					case err := <-done:
						t.Fatalf("runIntegrationSubShards returned early before callbacks completed: %v", err)
					default:
					}
					close(release)
					select {
					case err := <-done:
						if err != nil {
							t.Fatalf("passing sub-shards returned unexpected error: %v", err)
						}
					case <-t.Context().Done():
						t.Fatalf("runIntegrationSubShards did not return after release: %v", t.Context().Err())
					}
					if got := completed.Load(); got != 2 {
						t.Fatalf("completed sub-shards = %d, want 2", got)
					}
				})
		},
	)

	t.Run("Should finish each store replay before the upgrade processes and keep every receipt", func(t *testing.T) {
		t.Parallel()
		specs := integrationSubShardSpecs(goTestShard{total: 1}, 2)
		tests := map[string][]string{
			goIntegrationStorePackage: {"TestReplayA", "TestReplayB"},
			goSplitTestPackage:        {"TestUpgradeA", "TestUpgradeB"},
		}
		plans, _ := planIntegrationSubShardInvocations("globaldb", specs, tests, nil)
		dir := t.TempDir()
		replayErr, upgradeErr := errors.New("replay failed"), errors.New("upgrade failed")
		var replays atomic.Int32
		run := func(_ context.Context, sub goTestShard, index int, inv goUnitTestInvocation) error {
			args := goIntegrationInvocationArgsForStamp(dir, strconv.Itoa(sub.index), index, inv, "1")
			flag := slices.Index(args, "--jsonfile")
			if flag < 0 || flag+1 >= len(args) {
				return errors.New("missing receipt")
			}
			if err := os.WriteFile(args[flag+1], []byte(strings.Join(inv.tests, ",")), 0o600); err != nil {
				return err
			}
			if inv.packages[0] == goIntegrationStorePackage {
				replays.Add(1)
				return replayErr
			}
			if replays.Load() != 2 {
				t.Error("globaldb ran before the store replays completed")
			}
			return upgradeErr
		}
		err := runIntegrationPlan(t.Context(), specs, plans, run)
		if !errors.Is(err, replayErr) || !errors.Is(err, upgradeErr) {
			t.Fatalf("want errors from both phases, got %v", err)
		}
		for i, sub := range specs {
			for index, inv := range plans[i] {
				name := "gotest-shard" + strconv.Itoa(sub.index) + "-" + strconv.Itoa(index) + ".json"
				got, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil || string(got) != strings.Join(inv.tests, ",") {
					t.Fatalf("receipt %s = %q, %v, want %v", name, got, err, inv.tests)
				}
			}
		}
	})

	t.Run(
		"Should cover globaldb and store tests exactly once across 12 sub-shards with isolated env and receipts",
		func(t *testing.T) {
			t.Parallel()
			tests := map[string][]string{
				goSplitTestPackage:        make([]string, 0, 24),
				goIntegrationStorePackage: {"TestStore0", "TestStore1", "TestStore2", "TestStore3", "TestStore4"},
			}
			for i := range 24 {
				tests[goSplitTestPackage] = append(tests[goSplitTestPackage], "TestMig"+strconv.Itoa(i))
			}
			seenSubShards := map[int]int{}
			seenTests := map[string]int{}
			seenReceipts := map[string]int{}
			isoRoot := t.TempDir()
			receiptDir := t.TempDir()
			seenHomes := map[string]int{}
			seenTmp := map[string]int{}
			for runner := range 6 {
				for _, sub := range integrationSubShardSpecs(goTestShard{index: runner, total: 6}, 2) {
					seenSubShards[sub.index]++
					env, err := integrationSubShardEnv(isoRoot, sub, 2, "/shared/gocache", "/shared/gomodcache")
					if err != nil {
						t.Fatalf("integrationSubShardEnv(%+v): %v", sub, err)
					}
					if env["GOCACHE"] != "/shared/gocache" || env["GOMODCACHE"] != "/shared/gomodcache" {
						t.Fatalf("sub-shard %d did not preserve shared Go caches: %+v", sub.index, env)
					}
					if env[goIntegrationProcessesEnvVar] != "1" {
						t.Fatalf(
							"sub-shard %d process guard = %q, want 1",
							sub.index,
							env[goIntegrationProcessesEnvVar],
						)
					}
					if env[goGlobalDBUpgradeSlotsEnvVar] != "1" {
						t.Fatalf(
							"sub-shard %d upgrade slots = %q, want 1",
							sub.index,
							env[goGlobalDBUpgradeSlotsEnvVar],
						)
					}
					for _, dirKey := range []string{"HOME", "TMPDIR", "GOTMPDIR"} {
						if info, statErr := os.Stat(env[dirKey]); statErr != nil || !info.IsDir() {
							t.Fatalf("sub-shard %d %s=%q missing: %v", sub.index, dirKey, env[dirKey], statErr)
						}
					}
					seenHomes[env["HOME"]]++
					seenTmp[env["TMPDIR"]]++
					invs := partitionIntegrationInvocations(
						[]string{goSplitTestPackage, goIntegrationStorePackage},
						tests,
						nil,
						sub,
					)
					for invIdx, inv := range invs {
						args := gotestsumInvocationArgsForStamp(
							receiptDir,
							strconv.Itoa(sub.index),
							invIdx,
							inv.packages...,
						)
						jsonFlag := slices.Index(args, "--jsonfile")
						if jsonFlag < 0 || jsonFlag+1 >= len(args) {
							t.Fatalf("missing --jsonfile in args: %v", args)
						}
						receiptPath := args[jsonFlag+1]
						if !strings.HasPrefix(receiptPath, receiptDir+string(filepath.Separator)) {
							t.Fatalf("receipt %q outside %q", receiptPath, receiptDir)
						}
						seenReceipts[receiptPath]++
						for _, testName := range inv.tests {
							seenTests[inv.packages[0]+"#"+testName]++
						}
					}
				}
			}
			if len(seenSubShards) != 12 || len(seenHomes) != 12 || len(seenTmp) != 12 {
				t.Fatalf(
					"unique sub-shards=%d homes=%d tmp=%d, want 12 each",
					len(seenSubShards),
					len(seenHomes),
					len(seenTmp),
				)
			}
			for path, count := range seenReceipts {
				if count != 1 {
					t.Fatalf("receipt path %q written %d times, want 1", path, count)
				}
			}
			for pkg, names := range tests {
				for _, testName := range names {
					key := pkg + "#" + testName
					if seenTests[key] != 1 {
						t.Fatalf(
							"integration test %s executed %d times across 12 sub-shards, want 1",
							key,
							seenTests[key],
						)
					}
				}
			}
		},
	)

	t.Run(
		"Should cap globaldb upgrade slots at 2 for single-process runs and 1 per process when multi-process",
		func(t *testing.T) {
			t.Parallel()
			isoRoot := t.TempDir()
			for _, tc := range []struct {
				processes int
				want      string
			}{
				{processes: 1, want: "2"},
				{processes: 2, want: "1"},
				{processes: 3, want: "1"},
			} {
				single := integrationGlobalDBUpgradeSlotsEnv(tc.processes)
				if got := single[goGlobalDBUpgradeSlotsEnvVar]; got != tc.want {
					t.Fatalf(
						"integrationGlobalDBUpgradeSlotsEnv(%d)[%s] = %q, want %q",
						tc.processes,
						goGlobalDBUpgradeSlotsEnvVar,
						got,
						tc.want,
					)
				}
				subEnv, err := integrationSubShardEnv(
					isoRoot,
					goTestShard{index: tc.processes, total: 12},
					tc.processes,
					"/shared/gocache",
					"/shared/gomodcache",
				)
				if err != nil {
					t.Fatalf("integrationSubShardEnv(processes=%d): %v", tc.processes, err)
				}
				if got := subEnv[goGlobalDBUpgradeSlotsEnvVar]; got != tc.want {
					t.Fatalf(
						"integrationSubShardEnv(processes=%d)[%s] = %q, want %q",
						tc.processes,
						goGlobalDBUpgradeSlotsEnvVar,
						got,
						tc.want,
					)
				}
			}
		},
	)
}
