//go:build mage

// Suite: Go test shard census
// Invariant: Census weights load deterministically with positive defaults, the LPT partition
// covers every item exactly once with input-determined assignment, and census updates fold
// gotestsum events into stable rounded weights while removing deleted source entries.
// Boundary IN: Census JSON bytes, shard item lists, and gotestsum test2json events.
// Boundary OUT: Shard invocation building in gotest_lane.go.

package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoadGoTestCensus(t *testing.T) {
	t.Parallel()

	writeCensus := func(t *testing.T, content string) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "census.json")
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write census fixture: %v", err)
		}
		return path
	}

	t.Run("Should return no census for a missing file", func(t *testing.T) {
		t.Parallel()
		census, err := loadGoTestCensus(filepath.Join(t.TempDir(), "absent.json"))
		if err != nil {
			t.Fatalf("loadGoTestCensus() error = %v", err)
		}
		if census != nil {
			t.Fatalf("loadGoTestCensus() = %+v, want nil for a missing file", census)
		}
	})

	t.Run("Should reject invalid JSON", func(t *testing.T) {
		t.Parallel()
		_, err := loadGoTestCensus(writeCensus(t, "{not json"))
		if err == nil || !strings.Contains(err.Error(), "decode go test census") {
			t.Fatalf("loadGoTestCensus() error = %v, want decode failure", err)
		}
	})

	t.Run("Should reject non-positive defaults", func(t *testing.T) {
		t.Parallel()
		_, err := loadGoTestCensus(writeCensus(
			t,
			`{"defaultPackageSeconds": 0, "defaultSplitTestSeconds": 2, "packages": {}, "splitTests": {}}`,
		))
		if err == nil || !strings.Contains(err.Error(), "must be positive") {
			t.Fatalf("loadGoTestCensus() error = %v, want positive-defaults failure", err)
		}
	})

	t.Run("Should resolve known weights and fall back to defaults", func(t *testing.T) {
		t.Parallel()
		census, err := loadGoTestCensus(writeCensus(t, `{
			"defaultPackageSeconds": 2.5,
			"defaultSplitTestSeconds": 7.5,
			"packages": {"example.com/pkg": 42.5},
			"splitTests": {"TestKnown": 12.25}
		}`))
		if err != nil {
			t.Fatalf("loadGoTestCensus() error = %v", err)
		}
		if got := census.packageWeight("example.com/pkg"); got != 42.5 {
			t.Fatalf("packageWeight(known) = %v, want 42.5", got)
		}
		if got := census.packageWeight("example.com/unknown"); got != 2.5 {
			t.Fatalf("packageWeight(unknown) = %v, want default 2.5", got)
		}
		if got := census.splitTestWeight("TestKnown"); got != 12.25 {
			t.Fatalf("splitTestWeight(known) = %v, want 12.25", got)
		}
		if got := census.splitTestWeight("TestUnknown"); got != 7.5 {
			t.Fatalf("splitTestWeight(unknown) = %v, want default 7.5", got)
		}
	})

	t.Run("Should keep uniform weights without a census", func(t *testing.T) {
		t.Parallel()
		var census *goTestCensus
		if got := census.packageWeight("example.com/pkg"); got != 1 {
			t.Fatalf("nil census packageWeight() = %v, want 1", got)
		}
		if got := census.splitTestWeight("TestAny"); got != 1 {
			t.Fatalf("nil census splitTestWeight() = %v, want 1", got)
		}
	})
}

func TestMissingPackageCount(t *testing.T) {
	t.Parallel()

	t.Run("Should count only packages without a census entry", func(t *testing.T) {
		t.Parallel()
		census := &goTestCensus{
			DefaultPackageSeconds:   1,
			DefaultSplitTestSeconds: 1,
			Packages:                map[string]float64{"example.com/known": 3},
		}
		got := census.missingPackageCount([]string{"example.com/known", "example.com/new", goSplitTestPackage})
		if got != 1 {
			t.Fatalf("missingPackageCount() = %d, want 1 (split package and known entries excluded)", got)
		}
	})

	t.Run("Should report nothing without a census", func(t *testing.T) {
		t.Parallel()
		var census *goTestCensus
		if got := census.missingPackageCount([]string{"example.com/any"}); got != 0 {
			t.Fatalf("nil census missingPackageCount() = %d, want 0", got)
		}
	})
}

func TestPartitionGoShardItems(t *testing.T) {
	t.Parallel()

	t.Run("Should place every item in exactly one bin", func(t *testing.T) {
		t.Parallel()
		items := []goShardItem{
			{name: "a", weight: 3},
			{name: "b", weight: 1},
			{name: "c", weight: 4},
			{name: "d", weight: 1},
			{name: "e", weight: 5},
		}
		bins := partitionGoShardItems(items, 3)
		if len(bins) != 3 {
			t.Fatalf("partitionGoShardItems() bins = %d, want 3", len(bins))
		}
		counts := make(map[string]int, len(items))
		for _, bin := range bins {
			for _, item := range bin {
				counts[item.name]++
			}
		}
		for _, item := range items {
			if counts[item.name] != 1 {
				t.Fatalf("item %q assigned %d times, want exactly once", item.name, counts[item.name])
			}
		}
	})

	t.Run("Should balance weighted items with the LPT rule", func(t *testing.T) {
		t.Parallel()
		items := []goShardItem{
			{name: "heavy", weight: 10},
			{name: "medium", weight: 9},
			{name: "light-one", weight: 1},
			{name: "light-two", weight: 1},
			{name: "light-three", weight: 1},
		}
		bins := partitionGoShardItems(items, 2)
		loads := make([]float64, len(bins))
		for index, bin := range bins {
			for _, item := range bin {
				loads[index] += item.weight
			}
		}
		if loads[0] != 11 || loads[1] != 11 {
			t.Fatalf("bin loads = %v, want [11 11]", loads)
		}
	})

	t.Run("Should produce identical bins for identical inputs", func(t *testing.T) {
		t.Parallel()
		items := []goShardItem{
			{name: "b", weight: 2},
			{name: "a", weight: 2},
			{name: "c", weight: 7},
			{name: "d", weight: 3, splitTest: true},
		}
		first := partitionGoShardItems(items, 2)
		second := partitionGoShardItems(slices.Clone(items), 2)
		if !slices.EqualFunc(first, second, slices.Equal) {
			t.Fatalf("partitionGoShardItems() diverged: %v vs %v", first, second)
		}
	})
}

func TestGoTestObservation(t *testing.T) {
	t.Parallel()

	t.Run("Should record package and split-test durations from events", func(t *testing.T) {
		t.Parallel()
		observed := newGoTestObservation()
		observed.recordEvent(gotestsumEvent{Action: "pass", Package: "example.com/pkg", Elapsed: 4.2})
		observed.recordEvent(gotestsumEvent{Action: "fail", Package: "example.com/pkg", Elapsed: 6.8})
		observed.recordEvent(
			gotestsumEvent{Action: "pass", Package: goSplitTestPackage, Test: "TestSplit", Elapsed: 3.5},
		)
		if got := observed.packages["example.com/pkg"]; got != 6.8 {
			t.Fatalf("package duration = %v, want max 6.8", got)
		}
		if got := observed.splitTests["TestSplit"]; got != 3.5 {
			t.Fatalf("split test duration = %v, want 3.5", got)
		}
	})

	t.Run("Should ignore cached results, unfinished suites, and per-test regular events", func(t *testing.T) {
		t.Parallel()
		observed := newGoTestObservation()
		observed.recordEvent(gotestsumEvent{Action: "pass", Package: "example.com/pkg", Elapsed: 0})
		observed.recordEvent(gotestsumEvent{Action: "output", Package: "example.com/pkg", Elapsed: 9})
		observed.recordEvent(
			gotestsumEvent{Action: "pass", Package: goSplitTestPackage, Test: "TestSplit/sub", Elapsed: 2},
		)
		observed.recordEvent(
			gotestsumEvent{Action: "pass", Package: "example.com/pkg", Test: "TestRegular", Elapsed: 2},
		)
		if len(observed.packages) != 0 || len(observed.splitTests) != 0 {
			t.Fatalf("observation recorded ignored events: %+v / %+v", observed.packages, observed.splitTests)
		}
	})

	t.Run("Should charge parallel work to the completed suite without creating subtest shards", func(t *testing.T) {
		t.Parallel()
		observed := newGoTestObservation()
		for _, test := range []string{"TestMigrate/old", "TestMigrate/old/nested", "TestMigrate/new"} {
			observed.recordEvent(gotestsumEvent{Action: "pass", Package: goSplitTestPackage, Test: test, Elapsed: 12})
		}
		observed.recordEvent(gotestsumEvent{Action: "pass", Package: goSplitTestPackage, Test: "TestMigrate"})
		want := 24.0 / goUnitTestParallelism
		if len(observed.splitTests) != 1 || observed.splitTests["TestMigrate"] != want {
			t.Fatalf("split timings = %v, want only TestMigrate at %v seconds", observed.splitTests, want)
		}
	})

	t.Run("Should preserve sequential time and keep retry costs separate", func(t *testing.T) {
		t.Parallel()
		observed := newGoTestObservation()
		for _, action := range []string{"fail", "pass"} {
			observed.recordEvent(gotestsumEvent{
				Action: action, Package: goSplitTestPackage, Test: "TestRecover/child", Elapsed: 20,
			})
			observed.recordEvent(gotestsumEvent{
				Action: action, Package: goSplitTestPackage, Test: "TestRecover", Elapsed: 8,
			})
		}
		if got := observed.splitTests["TestRecover"]; got != 8 {
			t.Fatalf("retry timing = %v, want the slowest attempt at 8 seconds", got)
		}
	})

	t.Run(
		"Should ignore cached package passes with non-zero replay time and preserve prior weights",
		func(t *testing.T) {
			t.Parallel()
			pkg := "example.com/cached"
			observed := newGoTestObservation()
			observed.recordEvent(gotestsumEvent{Action: "start", Package: pkg})
			observed.recordEvent(gotestsumEvent{Action: "output", Package: pkg, Output: "PASS\n"})
			observed.recordEvent(
				gotestsumEvent{Action: "output", Package: pkg, Output: "ok  \t" + pkg + "\t(cached)\n"},
			)
			observed.recordEvent(gotestsumEvent{Action: "pass", Package: pkg, Elapsed: 0.02})
			if len(observed.packages) != 0 {
				t.Fatalf("cached package replay recorded into observation: %+v", observed.packages)
			}
			census := &goTestCensus{
				DefaultPackageSeconds:   1,
				DefaultSplitTestSeconds: 1,
				Packages:                map[string]float64{pkg: 404.24},
			}
			observed.applyTo(census)
			if got := census.Packages[pkg]; got != 404.24 {
				t.Fatalf("cached pass overwrote real package weight: got %v, want 404.24", got)
			}
			// A later uncached run of the same package must still record normally.
			observed.recordEvent(gotestsumEvent{Action: "start", Package: pkg})
			observed.recordEvent(gotestsumEvent{Action: "output", Package: pkg, Output: "ok  \t" + pkg + "\t12.500s\n"})
			observed.recordEvent(gotestsumEvent{Action: "pass", Package: pkg, Elapsed: 12.5})
			if got := observed.packages[pkg]; got != 12.5 {
				t.Fatalf("uncached follow-up duration = %v, want 12.5", got)
			}
		},
	)

	t.Run(
		"Should roll up multi-level nested parallel subtests when intermediate parents report zero",
		func(t *testing.T) {
			t.Parallel()
			observed := newGoTestObservation()
			observed.recordEvent(gotestsumEvent{Action: "run", Package: goSplitTestPackage, Test: "TestDeep"})
			observed.recordEvent(
				gotestsumEvent{Action: "pass", Package: goSplitTestPackage, Test: "TestDeep/mid/leafA", Elapsed: 4},
			)
			observed.recordEvent(
				gotestsumEvent{Action: "pass", Package: goSplitTestPackage, Test: "TestDeep/mid/leafB", Elapsed: 4},
			)
			observed.recordEvent(
				gotestsumEvent{Action: "pass", Package: goSplitTestPackage, Test: "TestDeep/mid", Elapsed: 0},
			)
			observed.recordEvent(
				gotestsumEvent{Action: "pass", Package: goSplitTestPackage, Test: "TestDeep", Elapsed: 0},
			)
			want := 8.0 / goUnitTestParallelism
			if got := observed.splitTests["TestDeep"]; got != want {
				t.Fatalf("nested parallel split timing = %v, want %v", got, want)
			}
		},
	)

	t.Run(
		"Should roll up parallel slash-named subtests without dropping parent elapsed time",
		func(t *testing.T) {
			t.Parallel()
			observed := newGoTestObservation()
			for _, event := range []gotestsumEvent{
				{Action: "run", Package: goSplitTestPackage, Test: "TestSlash"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestSlash/group"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestSlash/group/Should_classify_sdk/go/main.go"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestSlash/group/Should_classify_sdk/go/main.go"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestSlash/group/Should_classify_magefiles/main.go"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestSlash/group/Should_classify_magefiles/main.go"},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestSlash/group/Should_classify_sdk/go/main.go"},
				{
					Action:  "pass",
					Package: goSplitTestPackage,
					Test:    "TestSlash/group/Should_classify_sdk/go/main.go",
					Elapsed: 6,
				},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestSlash/group/Should_classify_magefiles/main.go"},
				{
					Action:  "pass",
					Package: goSplitTestPackage,
					Test:    "TestSlash/group/Should_classify_magefiles/main.go",
					Elapsed: 10,
				},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestSlash/group", Elapsed: 10},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestSlash", Elapsed: 0},
			} {
				observed.recordEvent(event)
			}
			wantSlash := 26.0 / goUnitTestParallelism
			if got := observed.splitTests["TestSlash"]; got != wantSlash {
				t.Fatalf("slash-name parallel timing = %v, want %v", got, wantSlash)
			}
		},
	)

	t.Run(
		"Should roll up sequential slash-named subtests to their intermediate parent without flattening",
		func(t *testing.T) {
			t.Parallel()
			observed := newGoTestObservation()
			// Sequential slash-named children under a nonzero parent must roll into
			// the intermediate parent (max(10, 16) = 16), not flatten to root (26).
			for _, event := range []gotestsumEvent{
				{Action: "run", Package: goSplitTestPackage, Test: "TestSlashSeq"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestSlashSeq/group"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestSlashSeq/group/Should_classify_sdk/go/main.go"},
				{
					Action:  "pass",
					Package: goSplitTestPackage,
					Test:    "TestSlashSeq/group/Should_classify_sdk/go/main.go",
					Elapsed: 6,
				},
				{Action: "run", Package: goSplitTestPackage, Test: "TestSlashSeq/group/Should_classify_magefiles/main.go"},
				{
					Action:  "pass",
					Package: goSplitTestPackage,
					Test:    "TestSlashSeq/group/Should_classify_magefiles/main.go",
					Elapsed: 10,
				},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestSlashSeq/group", Elapsed: 10},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestSlashSeq", Elapsed: 0},
			} {
				observed.recordEvent(event)
			}
			wantSlashSeq := 16.0 / goUnitTestParallelism
			if got := observed.splitTests["TestSlashSeq"]; got != wantSlashSeq {
				t.Fatalf("slash-name sequential rollup timing = %v, want %v", got, wantSlashSeq)
			}
		},
	)

	t.Run(
		"Should ignore a paused slash-prefix sibling when attributing a later sibling",
		func(t *testing.T) {
			t.Parallel()
			observed := newGoTestObservation()
			for _, event := range []gotestsumEvent{
				{Action: "run", Package: goSplitTestPackage, Test: "TestRoutes"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestRoutes/GET_/api/terminals"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestRoutes/GET_/api/terminals"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestRoutes/GET_/api/terminals/stream"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestRoutes/GET_/api/terminals/stream"},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestRoutes/GET_/api/terminals"},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestRoutes/GET_/api/terminals", Elapsed: 8},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestRoutes/GET_/api/terminals/stream"},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestRoutes/GET_/api/terminals/stream", Elapsed: 12},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestRoutes", Elapsed: 0},
			} {
				observed.recordEvent(event)
			}
			wantRoutes := 20.0 / goUnitTestParallelism
			if got := observed.splitTests["TestRoutes"]; got != wantRoutes {
				t.Fatalf("paused-sibling slash-prefix timing = %v, want %v", got, wantRoutes)
			}
		},
	)

	t.Run(
		"Should not count sequential wrapper waiting time as additional parallel work",
		func(t *testing.T) {
			t.Parallel()
			observed := newGoTestObservation()
			// Parallel test P blocks on sequential wrapper W while W waits for four
			// 1-second parallel children, so P.Elapsed (1s) includes waiting for W.
			for _, event := range []gotestsumEvent{
				{Action: "run", Package: goSplitTestPackage, Test: "TestWaitWrapper"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestWaitWrapper/P"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestWaitWrapper/P"},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestWaitWrapper/P"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W/c1"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W/c1"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W/c2"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W/c2"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W/c3"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W/c3"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W/c4"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W/c4"},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W/c1"},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W/c1", Elapsed: 1},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W/c2"},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W/c2", Elapsed: 1},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W/c3"},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W/c3", Elapsed: 1},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W/c4"},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W/c4", Elapsed: 1},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestWaitWrapper/P/W", Elapsed: 0},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestWaitWrapper/P", Elapsed: 1},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestWaitWrapper", Elapsed: 0},
			} {
				observed.recordEvent(event)
			}
			want := 4.0 / goUnitTestParallelism
			if got := observed.splitTests["TestWaitWrapper"]; got != want {
				t.Fatalf("sequential wrapper wait timing = %v, want %v", got, want)
			}
		},
	)

	t.Run(
		"Should preserve ambiguous concurrent slash-prefix parallel child timing in either completion order",
		func(t *testing.T) {
			t.Parallel()
			for _, tc := range []struct {
				name       string
				finishTail []gotestsumEvent
			}{
				{
					name: "Should preserve weight when colliding sibling completes before child",
					finishTail: []gotestsumEvent{
						{Action: "pass", Package: goSplitTestPackage, Test: "TestAmbiguous/group/leaf", Elapsed: 8},
						{
							Action:  "pass",
							Package: goSplitTestPackage,
							Test:    "TestAmbiguous/group/leaf/child",
							Elapsed: 12,
						},
						{Action: "pass", Package: goSplitTestPackage, Test: "TestAmbiguous/group", Elapsed: 4},
					},
				},
				{
					name: "Should preserve weight when parallel child completes before colliding sibling",
					finishTail: []gotestsumEvent{
						{
							Action:  "pass",
							Package: goSplitTestPackage,
							Test:    "TestAmbiguous/group/leaf/child",
							Elapsed: 12,
						},
						{Action: "pass", Package: goSplitTestPackage, Test: "TestAmbiguous/group/leaf", Elapsed: 8},
						{Action: "pass", Package: goSplitTestPackage, Test: "TestAmbiguous/group", Elapsed: 4},
					},
				},
			} {
				t.Run(tc.name, func(t *testing.T) {
					t.Parallel()
					observed := newGoTestObservation()
					prefix := []gotestsumEvent{
						{Action: "run", Package: goSplitTestPackage, Test: "TestAmbiguous"},
						{Action: "run", Package: goSplitTestPackage, Test: "TestAmbiguous/group/leaf"},
						{Action: "pause", Package: goSplitTestPackage, Test: "TestAmbiguous/group/leaf"},
						{Action: "run", Package: goSplitTestPackage, Test: "TestAmbiguous/group"},
						{Action: "pause", Package: goSplitTestPackage, Test: "TestAmbiguous/group"},
						{Action: "cont", Package: goSplitTestPackage, Test: "TestAmbiguous/group/leaf"},
						{Action: "cont", Package: goSplitTestPackage, Test: "TestAmbiguous/group"},
						{Action: "run", Package: goSplitTestPackage, Test: "TestAmbiguous/group/leaf/child"},
						{Action: "pause", Package: goSplitTestPackage, Test: "TestAmbiguous/group/leaf/child"},
						{Action: "cont", Package: goSplitTestPackage, Test: "TestAmbiguous/group/leaf/child"},
					}
					for _, event := range prefix {
						observed.recordEvent(event)
					}
					for _, event := range tc.finishTail {
						observed.recordEvent(event)
					}
					observed.recordEvent(
						gotestsumEvent{Action: "pass", Package: goSplitTestPackage, Test: "TestAmbiguous", Elapsed: 0},
					)
					want := 24.0 / goUnitTestParallelism
					if got := observed.splitTests["TestAmbiguous"]; got != want {
						t.Fatalf("ambiguous timing = %v, want %v", got, want)
					}
				})
			}
		},
	)

	t.Run(
		"Should forward completed parallel child work when a nested wrapper skips",
		func(t *testing.T) {
			t.Parallel()
			observed := newGoTestObservation()
			for _, event := range []gotestsumEvent{
				{Action: "run", Package: goSplitTestPackage, Test: "TestSkippedWrapper"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestSkippedWrapper/wrapper"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestSkippedWrapper/wrapper"},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestSkippedWrapper/wrapper"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestSkippedWrapper/wrapper/child"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestSkippedWrapper/wrapper/child"},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestSkippedWrapper/wrapper/child"},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestSkippedWrapper/wrapper/child", Elapsed: 16},
				{Action: "skip", Package: goSplitTestPackage, Test: "TestSkippedWrapper/wrapper", Elapsed: 0.05},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestSkippedWrapper", Elapsed: 1},
			} {
				observed.recordEvent(event)
			}
			want := 16.0 / goUnitTestParallelism
			if got := observed.splitTests["TestSkippedWrapper"]; got != want {
				t.Fatalf("skipped wrapper timing = %v, want %v", got, want)
			}
		},
	)

	t.Run(
		"Should not create a weight when a nested wrapper skips without completed child work",
		func(t *testing.T) {
			t.Parallel()
			observed := newGoTestObservation()
			for _, event := range []gotestsumEvent{
				{Action: "run", Package: goSplitTestPackage, Test: "TestEmptySkip"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestEmptySkip/wrapper"},
				{Action: "skip", Package: goSplitTestPackage, Test: "TestEmptySkip/wrapper", Elapsed: 0.05},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestEmptySkip", Elapsed: 0},
			} {
				observed.recordEvent(event)
			}
			if _, exists := observed.splitTests["TestEmptySkip"]; exists {
				t.Fatalf("empty skipped wrapper unexpectedly recorded weight: %+v", observed.splitTests)
			}
		},
	)

	t.Run(
		"Should scale top-level parallel tests like parallel subtests while keeping sequential tests unscaled",
		func(t *testing.T) {
			t.Parallel()
			observed := newGoTestObservation()
			for _, event := range []gotestsumEvent{
				{Action: "run", Package: goSplitTestPackage, Test: "TestTopParLeaf"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestTopParLeaf"},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestTopParLeaf"},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestTopParLeaf", Elapsed: 120},
				{Action: "run", Package: goSplitTestPackage, Test: "TestTopParSeqChild"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestTopParSeqChild"},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestTopParSeqChild"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestTopParSeqChild/sub"},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestTopParSeqChild/sub", Elapsed: 120},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestTopParSeqChild", Elapsed: 120},
				{Action: "run", Package: goSplitTestPackage, Test: "TestTopParParChild"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestTopParParChild"},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestTopParParChild"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestTopParParChild/sub"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestTopParParChild/sub"},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestTopParParChild/sub"},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestTopParParChild/sub", Elapsed: 120},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestTopParParChild", Elapsed: 0},
				{Action: "run", Package: goSplitTestPackage, Test: "TestTopParSetupChild"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestTopParSetupChild"},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestTopParSetupChild"},
				{Action: "run", Package: goSplitTestPackage, Test: "TestTopParSetupChild/sub"},
				{Action: "pause", Package: goSplitTestPackage, Test: "TestTopParSetupChild/sub"},
				{Action: "cont", Package: goSplitTestPackage, Test: "TestTopParSetupChild/sub"},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestTopParSetupChild/sub", Elapsed: 100},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestTopParSetupChild", Elapsed: 20},
				{Action: "run", Package: goSplitTestPackage, Test: "TestTopSequential"},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestTopSequential", Elapsed: 120},
			} {
				observed.recordEvent(event)
			}
			wantParallel := 120.0 / goUnitTestParallelism
			for _, name := range []string{
				"TestTopParLeaf",
				"TestTopParSeqChild",
				"TestTopParParChild",
				"TestTopParSetupChild",
			} {
				if got := observed.splitTests[name]; got != wantParallel {
					t.Fatalf("%s weight = %v, want %v", name, got, wantParallel)
				}
			}
			if got := observed.splitTests["TestTopSequential"]; got != 120 {
				t.Fatalf("TestTopSequential weight = %v, want 120", got)
			}
		},
	)

	t.Run(
		"Should calibrate parallel split weights to shard wall time and average across independent files",
		func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			pkg := goSplitTestPackage
			writeReceipt := func(name string, lines []string) string {
				t.Helper()
				path := filepath.Join(root, name)
				if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				return path
			}
			// Run 1: 1 sequential test (100s) + 2 parallel tests (200s each -> 50s each at /4).
			// Actual shard wall is 300s (remaining 200s across 100s parSum -> 2x scale -> 100s each).
			file1 := writeReceipt("run1.json", []string{
				fmt.Sprintf(`{"Action":"start","Package":%q}`, pkg),
				fmt.Sprintf(`{"Action":"run","Package":%q,"Test":"TestSeq"}`, pkg),
				fmt.Sprintf(`{"Action":"pass","Package":%q,"Test":"TestSeq","Elapsed":100}`, pkg),
				fmt.Sprintf(`{"Action":"run","Package":%q,"Test":"TestParA"}`, pkg),
				fmt.Sprintf(`{"Action":"pause","Package":%q,"Test":"TestParA"}`, pkg),
				fmt.Sprintf(`{"Action":"cont","Package":%q,"Test":"TestParA"}`, pkg),
				fmt.Sprintf(`{"Action":"pass","Package":%q,"Test":"TestParA","Elapsed":200}`, pkg),
				fmt.Sprintf(`{"Action":"run","Package":%q,"Test":"TestParB"}`, pkg),
				fmt.Sprintf(`{"Action":"pause","Package":%q,"Test":"TestParB"}`, pkg),
				fmt.Sprintf(`{"Action":"cont","Package":%q,"Test":"TestParB"}`, pkg),
				fmt.Sprintf(`{"Action":"pass","Package":%q,"Test":"TestParB","Elapsed":200}`, pkg),
				fmt.Sprintf(`{"Action":"pass","Package":%q,"Elapsed":300}`, pkg),
			})
			// Run 2 (faster VM): TestSeq=60s, TestParA=120s, TestParB=120s, shard wall=180s -> 60s each.
			file2 := writeReceipt("run2.json", []string{
				fmt.Sprintf(`{"Action":"start","Package":%q}`, pkg),
				fmt.Sprintf(`{"Action":"run","Package":%q,"Test":"TestSeq"}`, pkg),
				fmt.Sprintf(`{"Action":"pass","Package":%q,"Test":"TestSeq","Elapsed":60}`, pkg),
				fmt.Sprintf(`{"Action":"run","Package":%q,"Test":"TestParA"}`, pkg),
				fmt.Sprintf(`{"Action":"pause","Package":%q,"Test":"TestParA"}`, pkg),
				fmt.Sprintf(`{"Action":"cont","Package":%q,"Test":"TestParA"}`, pkg),
				fmt.Sprintf(`{"Action":"pass","Package":%q,"Test":"TestParA","Elapsed":120}`, pkg),
				fmt.Sprintf(`{"Action":"run","Package":%q,"Test":"TestParB"}`, pkg),
				fmt.Sprintf(`{"Action":"pause","Package":%q,"Test":"TestParB"}`, pkg),
				fmt.Sprintf(`{"Action":"cont","Package":%q,"Test":"TestParB"}`, pkg),
				fmt.Sprintf(`{"Action":"pass","Package":%q,"Test":"TestParB","Elapsed":120}`, pkg),
				fmt.Sprintf(`{"Action":"pass","Package":%q,"Elapsed":180}`, pkg),
			})
			observed := newGoTestObservation()
			observed.lane = "integration"
			if err := observed.readGotestsumJSONFile(file1); err != nil {
				t.Fatal(err)
			}
			if got := observed.splitTests[pkg+"#TestSeq"]; got != 100 {
				t.Fatalf("run1 TestSeq = %v, want 100 (unscaled sequential)", got)
			}
			if got := observed.splitTests[pkg+"#TestParA"]; got != 100 {
				t.Fatalf("run1 TestParA = %v, want 100 (calibrated to 300s wall)", got)
			}
			if err := observed.readGotestsumJSONFile(file2); err != nil {
				t.Fatal(err)
			}
			if got := observed.splitTests[pkg+"#TestSeq"]; got != 80 {
				t.Fatalf("2-run mean TestSeq = %v, want 80", got)
			}
			if got := observed.splitTests[pkg+"#TestParA"]; got != 80 {
				t.Fatalf("2-run mean TestParA = %v, want 80", got)
			}
		},
	)

	t.Run("Should fold observations into the census with median defaults", func(t *testing.T) {
		t.Parallel()
		census := &goTestCensus{
			DefaultPackageSeconds:   1,
			DefaultSplitTestSeconds: 1,
			Packages:                map[string]float64{"example.com/kept": 2},
		}
		observed := newGoTestObservation()
		observed.packages["example.com/pkg"] = 10.456
		observed.splitTests["TestSplit"] = 4.004
		observed.applyTo(census)
		if got := census.Packages["example.com/pkg"]; got != 10.46 {
			t.Fatalf("folded package weight = %v, want rounded 10.46", got)
		}
		if got := census.Packages["example.com/kept"]; got != 2 {
			t.Fatalf("unobserved package weight = %v, want kept 2", got)
		}
		if got := census.SplitTests["TestSplit"]; got != 4 {
			t.Fatalf("folded split-test weight = %v, want rounded 4", got)
		}
		if census.DefaultPackageSeconds != 10.46 || census.DefaultSplitTestSeconds != 4 {
			t.Fatalf(
				"defaults = (%v, %v), want medians (10.46, 4)",
				census.DefaultPackageSeconds,
				census.DefaultSplitTestSeconds,
			)
		}
	})
}

func TestCensusPruneMissingSource(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should preserve existing source across build tags and discard removed packages and tests",
		func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writeTestFile(t, root, "internal/kept/platform_windows.go", "//go:build windows\n\npackage kept\n")
			writeTestFile(t, root, "internal/store/globaldb/kept_test.go",
				"package globaldb\nimport \"testing\"\nfunc TestKept(t *testing.T) {}\n")
			census := &goTestCensus{
				DefaultPackageSeconds:   1,
				DefaultSplitTestSeconds: 1,
				Packages: map[string]float64{
					compozyModulePath + "internal/kept":    2,
					compozyModulePath + "internal/removed": 99,
				},
				SplitTests: map[string]float64{"TestKept": 3, "TestRemoved": 99},
			}
			if err := census.pruneMissingSource(root); err != nil {
				t.Fatalf("pruneMissingSource() error = %v", err)
			}
			if len(census.Packages) != 1 || census.Packages[compozyModulePath+"internal/kept"] != 2 {
				t.Fatalf("package weights = %v, want only existing source weight 2", census.Packages)
			}
			if len(census.SplitTests) != 1 || census.SplitTests["TestKept"] != 3 {
				t.Fatalf("split weights = %v, want only existing test weight 3", census.SplitTests)
			}
			if census.DefaultPackageSeconds != 2 || census.DefaultSplitTestSeconds != 3 {
				t.Fatalf("defaults = (%v, %v), want retained medians (2, 3)",
					census.DefaultPackageSeconds, census.DefaultSplitTestSeconds)
			}
		},
	)
}

// TestCensusUpdateBootstrap owns the integration-first persisted census contract.
func TestCensusUpdateBootstrap(t *testing.T) {
	t.Run("Should bootstrap integration and preserve census on source parsing failure", func(t *testing.T) {
		root := t.TempDir()
		t.Chdir(root)
		t.Setenv("COMPOZY_CENSUS_LANE", "integration")
		t.Setenv("CENSUS_RUN_ID", "trusted-run")
		writeTestFile(t, root, "magefiles/.keep", "")
		writeTestFile(
			t, root, "receipts/gotest-shard0-0.json",
			`{"Action":"pass","Package":"example/package","Elapsed":2}`,
		)
		if err := TestCensusUpdate("receipts"); err != nil {
			t.Fatal(err)
		}
		census, err := loadGoTestCensus(goTestCensusPath)
		if err != nil {
			t.Fatal(err)
		}
		if census.Integration == nil || census.Integration.SourceRun != "trusted-run" {
			t.Fatalf("integration provenance missing: %+v", census)
		}
		if census.DefaultPackageSeconds <= 0 || census.DefaultSplitTestSeconds <= 0 {
			t.Fatalf("root defaults invalid: %+v", census)
		}
		before, err := os.ReadFile(goTestCensusPath)
		if err != nil {
			t.Fatal(err)
		}
		writeTestFile(t, root, "internal/daemon/broken_test.go", "package daemon\nfunc broken(")
		writeTestFile(
			t, root, "receipts/gotest-shard0-0.json",
			`{"Action":"pass","Package":"github.com/compozy/compozy/internal/daemon",`+
				`"Test":"TestObserved","Elapsed":3}`,
		)
		t.Setenv("CENSUS_RUN_ID", "must-not-persist")
		if err := TestCensusUpdate("receipts"); err == nil ||
			!strings.Contains(err.Error(), "parse "+filepath.Join("internal", "daemon", "broken_test.go")+":") {
			t.Fatalf("expected broken source parsing error, got %v", err)
		}
		after, err := os.ReadFile(goTestCensusPath)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, after) {
			t.Fatal("failed refresh changed persisted census or provenance")
		}
	})
}

func TestIntegrationObservationIdentity(t *testing.T) {
	t.Parallel()
	t.Run("Should keep equal test names in different packages separate", func(t *testing.T) {
		t.Parallel()
		observed := newGoTestObservation()
		observed.lane = "integration"
		for index, pkg := range []string{
			goSplitTestPackage,
			compozyModulePath + "internal/daemon",
			compozyModulePath + "internal/store",
			compozyModulePath + "internal/session",
		} {
			observed.recordEvent(
				gotestsumEvent{Action: "pass", Package: pkg, Test: "TestSame", Elapsed: float64(index + 1)},
			)
			if got := observed.splitTests[pkg+"#TestSame"]; got != float64(index+1) {
				t.Fatalf("%s weight = %v", pkg, got)
			}
		}
		if len(observed.splitTests) != 4 {
			t.Fatalf("weights = %v", observed.splitTests)
		}
	})
	t.Run("Should retain failed shard and split-test timings", func(t *testing.T) {
		t.Parallel()
		observed := newGoTestObservation()
		observed.lane = "integration"
		observed.recordEvent(gotestsumEvent{Action: "fail", Package: goSplitTestPackage, Elapsed: 12})
		observed.recordEvent(gotestsumEvent{Action: "fail", Package: goSplitTestPackage, Test: "TestSame", Elapsed: 5})
		if observed.packages[goSplitTestPackage] != 12 || observed.splitTests[goSplitTestPackage+"#TestSame"] != 5 {
			t.Fatalf("failed shard timings lost: %+v / %+v", observed.packages, observed.splitTests)
		}
	})
	t.Run("Should derive parallel parent weights from subtests in the integration lane", func(t *testing.T) {
		t.Parallel()
		observed := newGoTestObservation()
		observed.lane = "integration"
		observed.recordEvent(gotestsumEvent{Action: "run", Package: goSplitTestPackage, Test: "TestScale"})
		observed.recordEvent(gotestsumEvent{
			Action:  "pass",
			Package: goSplitTestPackage,
			Test:    "TestScale/sub",
			Elapsed: 400,
		})
		observed.recordEvent(gotestsumEvent{
			Action:  "pass",
			Package: goSplitTestPackage,
			Test:    "TestScale",
			Elapsed: 0,
		})
		observed.recordEvent(gotestsumEvent{Action: "run", Package: goSplitTestPackage, Test: "TestNested"})
		observed.recordEvent(gotestsumEvent{
			Action:  "pass",
			Package: goSplitTestPackage,
			Test:    "TestNested/group/leaf",
			Elapsed: 20,
		})
		observed.recordEvent(gotestsumEvent{
			Action:  "pass",
			Package: goSplitTestPackage,
			Test:    "TestNested/group",
			Elapsed: 0,
		})
		observed.recordEvent(gotestsumEvent{
			Action:  "pass",
			Package: goSplitTestPackage,
			Test:    "TestNested",
			Elapsed: 0,
		})
		if got, want := observed.splitTests[goSplitTestPackage+"#TestScale"], 400.0/goUnitTestParallelism; got != want {
			t.Fatalf("TestScale integration parallel weight = %v, want %v", got, want)
		}
		if got, want := observed.splitTests[goSplitTestPackage+"#TestNested"], 20.0/goUnitTestParallelism; got != want {
			t.Fatalf("TestNested integration parallel weight = %v, want %v", got, want)
		}
	})
	t.Run(
		"Should discard replayed package and split-test weights from a cached integration attempt",
		func(t *testing.T) {
			t.Parallel()
			pkg := compozyModulePath + "internal/cli"
			observed := newGoTestObservation()
			observed.lane = "integration"
			for _, event := range []gotestsumEvent{
				{Action: "start", Package: pkg},
				{Action: "run", Package: pkg, Test: "TestCached"},
				{Action: "run", Package: pkg, Test: "TestCached/child"},
				{Action: "pause", Package: pkg, Test: "TestCached/child"},
				{Action: "cont", Package: pkg, Test: "TestCached/child"},
				{Action: "pass", Package: pkg, Test: "TestCached/child", Elapsed: 12},
				{Action: "pass", Package: pkg, Test: "TestCached", Elapsed: 0},
				{Action: "output", Package: pkg, Output: "ok  \t" + pkg + "\t(cached)\n"},
				{Action: "pass", Package: pkg, Elapsed: 0.01},
			} {
				observed.recordEvent(event)
			}
			if len(observed.packages) != 0 || len(observed.splitTests) != 0 {
				t.Fatalf("cached integration replay recorded weights: pkgs=%+v splits=%+v",
					observed.packages, observed.splitTests)
			}
		},
	)
	t.Run("Should retain earlier uncached integration weights when a later attempt is cached", func(t *testing.T) {
		t.Parallel()
		pkg := compozyModulePath + "internal/cli"
		observed := newGoTestObservation()
		observed.lane = "integration"
		for _, event := range []gotestsumEvent{
			{Action: "start", Package: pkg},
			{Action: "run", Package: pkg, Test: "TestUncached"},
			{Action: "pass", Package: pkg, Test: "TestUncached", Elapsed: 10},
			{Action: "output", Package: pkg, Output: "ok  \t" + pkg + "\t10.000s\n"},
			{Action: "pass", Package: pkg, Elapsed: 10},
			{Action: "start", Package: pkg},
			{Action: "run", Package: pkg, Test: "TestUncached"},
			{Action: "pass", Package: pkg, Test: "TestUncached", Elapsed: 3},
			{Action: "output", Package: pkg, Output: "ok  \t" + pkg + "\t(cached)\n"},
			{Action: "pass", Package: pkg, Elapsed: 0.01},
		} {
			observed.recordEvent(event)
		}
		if got := observed.splitTests[pkg+"#TestUncached"]; got != 10 {
			t.Fatalf("uncached split-test weight overwritten by cached replay: got %v, want 10", got)
		}
		if got := observed.packages[pkg]; got != 10 {
			t.Fatalf("uncached package weight = %v, want 10", got)
		}
	})
	t.Run(
		"Should flush completed uncached split-test weights when an integration receipt ends mid-package",
		func(t *testing.T) {
			t.Parallel()
			pkg := compozyModulePath + "internal/daemon"
			root := t.TempDir()
			writeTestFile(t, root, "interrupted.json", strings.Join([]string{
				fmt.Sprintf(`{"Action":"start","Package":%q}`, pkg),
				fmt.Sprintf(`{"Action":"run","Package":%q,"Test":"TestCompletedBeforeTimeout"}`, pkg),
				fmt.Sprintf(`{"Action":"pass","Package":%q,"Test":"TestCompletedBeforeTimeout","Elapsed":14.5}`, pkg),
				fmt.Sprintf(`{"Action":"run","Package":%q,"Test":"TestStillRunningAtTimeout"}`, pkg),
			}, "\n"))
			observed := newGoTestObservation()
			observed.lane = "integration"
			if err := observed.readGotestsumJSONFile(filepath.Join(root, "interrupted.json")); err != nil {
				t.Fatal(err)
			}
			if got := observed.splitTests[pkg+"#TestCompletedBeforeTimeout"]; got != 14.5 {
				t.Fatalf("interrupted receipt split-test weight = %v, want 14.5", got)
			}
			if _, exists := observed.splitTests[pkg+"#TestStillRunningAtTimeout"]; exists {
				t.Fatalf("unfinished test unexpectedly recorded weight: %+v", observed.splitTests)
			}
		},
	)
	t.Run("Should drop cached split-test weights when a receipt ends after the cache marker", func(t *testing.T) {
		t.Parallel()
		pkg := compozyModulePath + "internal/daemon"
		root := t.TempDir()
		writeTestFile(t, root, "cached-eof.json", strings.Join([]string{
			fmt.Sprintf(`{"Action":"start","Package":%q}`, pkg),
			fmt.Sprintf(`{"Action":"run","Package":%q,"Test":"TestCachedBeforeEOF"}`, pkg),
			fmt.Sprintf(`{"Action":"pass","Package":%q,"Test":"TestCachedBeforeEOF","Elapsed":7.5}`, pkg),
			fmt.Sprintf(`{"Action":"output","Package":%q,"Output":"ok  \t%s\t(cached)\n"}`, pkg, pkg),
		}, "\n"))
		observed := newGoTestObservation()
		observed.lane = "integration"
		if err := observed.readGotestsumJSONFile(filepath.Join(root, "cached-eof.json")); err != nil {
			t.Fatal(err)
		}
		if len(observed.splitTests) != 0 {
			t.Fatalf("cached EOF receipt recorded split-test weights: %+v", observed.splitTests)
		}
	})
	t.Run("Should roll up slash-named parallel integration subtests to their real parent", func(t *testing.T) {
		t.Parallel()
		pkg := compozyModulePath + "scripts"
		observed := newGoTestObservation()
		observed.lane = "integration"
		for _, event := range []gotestsumEvent{
			{Action: "run", Package: pkg, Test: "TestGateEvidenceBehavior"},
			{Action: "run", Package: pkg, Test: "TestGateEvidenceBehavior/Should_select_lanes"},
			{
				Action:  "run",
				Package: pkg,
				Test:    "TestGateEvidenceBehavior/Should_select_lanes/Should_classify_sdk/go/main.go",
			},
			{
				Action:  "pass",
				Package: pkg,
				Test:    "TestGateEvidenceBehavior/Should_select_lanes/Should_classify_sdk/go/main.go",
				Elapsed: 8,
			},
			{Action: "pass", Package: pkg, Test: "TestGateEvidenceBehavior/Should_select_lanes", Elapsed: 4},
			{Action: "pass", Package: pkg, Test: "TestGateEvidenceBehavior", Elapsed: 0},
		} {
			observed.recordEvent(event)
		}
		want := 8.0 / goUnitTestParallelism
		if got := observed.splitTests[pkg+"#TestGateEvidenceBehavior"]; got != want {
			t.Fatalf("integration slash-name weight = %v, want %v", got, want)
		}
	})
}

// Invariant: only fail-then-pass receipts count as flakes, persistent failures
// stay failures, and duplicate shard downloads do not inflate the rolling ledger.
// Owner: Mage census; canonical suite: gotest_census_test.go.
func TestFlakeReceipts(t *testing.T) {
	t.Parallel()
	t.Run("Should report recovered Go tests and reject a skipped retry", func(t *testing.T) {
		t.Parallel()
		input := `{"Package":"p","Test":"TestFlaky/sub","Action":"output","Output":"   db_test.go:30: context deadline exceeded at /private/thing"}
{"Package":"p","Test":"TestFlaky/sub","Action":"fail"}
{"Package":"p","Test":"TestFlaky/sub","Action":"pass"}
{"Package":"p","Test":"TestBroken","Action":"fail"}
{"Package":"p","Test":"TestBroken","Action":"fail"}
{"Package":"p","Test":"TestSkipped","Action":"fail"}
{"Package":"p","Test":"TestSkipped","Action":"skip"}
{"Package":"other","Test":"TestFlaky/sub","Action":"pass"}
{"Package":"p","Action":"fail"}`
		got, err := readGoFlakes(strings.NewReader(input))
		if err == nil || !strings.Contains(err.Error(), "TestSkipped ended with skip after failure") {
			t.Fatalf("skipped retry was not rejected: %v", err)
		}
		if len(got) != 1 || got[0].Test != "p#TestFlaky/sub" || got[0].Attempt != 2 ||
			got[0].Failure != "db_test.go:30 context deadline exceeded" {
			t.Fatalf("flakes = %+v", got)
		}
	})
	t.Run("Should identify the malformed Go receipt line", func(t *testing.T) {
		t.Parallel()
		if _, err := readGoFlakes(strings.NewReader("{}\nbroken JSON")); err == nil ||
			!strings.Contains(err.Error(), "decode gotest event at line 2") {
			t.Fatalf("expected malformed event at line 2, got %v", err)
		}
	})
	t.Run(
		"Should reject a failed leaf missing from the retry without reporting its parent as recovered",
		func(t *testing.T) {
			t.Parallel()
			input := `{"Package":"p","Test":"TestParent/leaf","Action":"fail"}
{"Package":"p","Test":"TestParent","Action":"fail"}
{"Package":"p","Test":"TestParent","Action":"pass"}
{"Package":"p","Test":"TestRecovered","Action":"fail"}
{"Package":"p","Test":"TestRecovered","Action":"pass"}`
			got, err := readGoFlakes(strings.NewReader(input))
			if err == nil ||
				!strings.Contains(err.Error(), "p#TestParent/leaf ended with fail after failure; retry must pass") {
				t.Fatalf("expected missing leaf rejection, got %v", err)
			}
			if len(got) != 1 || got[0].Test != "p#TestRecovered" || got[0].Attempt != 2 {
				t.Fatalf("genuine recovery lost or parent misclassified: %+v", got)
			}
		},
	)
	t.Run("Should attribute a recovered nested subtest once without conflating other packages", func(t *testing.T) {
		t.Parallel()
		var input strings.Builder
		for _, test := range []string{"TestParent", "TestParent/sub", "TestParent/sub/leaf", "TestParent/other"} {
			for _, action := range []string{"fail", "pass"} {
				fmt.Fprintf(&input, `{"Package":"p","Test":%q,"Action":%q}`+"\n", test, action)
			}
		}
		input.WriteString(`{"Package":"other","Test":"TestParent","Action":"fail"}` + "\n")
		input.WriteString(`{"Package":"other","Test":"TestParent","Action":"pass"}` + "\n")
		got, err := readGoFlakes(strings.NewReader(input.String()))
		if err != nil {
			t.Fatal(err)
		}
		names := make([]string, 0, len(got))
		for _, receipt := range got {
			names = append(names, receipt.Test)
		}
		slices.Sort(names)
		want := []string{"other#TestParent", "p#TestParent/other", "p#TestParent/sub/leaf"}
		if !slices.Equal(names, want) {
			t.Fatalf("recovered tests=%v want=%v", names, want)
		}
	})
	t.Run("Should classify Playwright retries by outcome rather than attempt count", func(t *testing.T) {
		t.Parallel()
		var report playwrightCensus
		input := `{"suites":[{"suites":[{"specs":[{"file":"os.spec.ts","title":"tabs","tests":[
{"expectedStatus":"passed","projectName":"chromium","results":[{"status":"timedOut","retry":0},{"status":"passed","retry":1}]},
{"expectedStatus":"passed","results":[{"status":"failed","retry":0},{"status":"failed","retry":1}]},
{"expectedStatus":"failed","results":[{"status":"passed","retry":0},{"status":"failed","retry":1}]},
{"expectedStatus":"passed","results":[{"status":"passed","retry":0}]}
]}]}]}]}`
		if err := json.Unmarshal([]byte(input), &report); err != nil {
			t.Fatal(err)
		}
		got, err := report.flakes()
		if err == nil || !strings.Contains(err.Error(), "ended with failed after failure; retry must pass") {
			t.Fatalf("expected persistent Playwright failure, got %v", err)
		}
		if len(got) != 1 || got[0].Attempt != 2 || got[0].Test != "os.spec.ts#tabs [chromium]" {
			t.Fatalf("flakes = %+v", got)
		}
	})
	t.Run("Should preserve equal Playwright leaf titles under different suites", func(t *testing.T) {
		t.Parallel()
		var report playwrightCensus
		input := `{"suites":[{"title":"os.spec.ts","suites":[
{"title":"create","specs":[{"file":"os.spec.ts","title":"Should save","tests":[{"expectedStatus":"passed","projectName":"chromium","results":[{"status":"failed","retry":0},{"status":"passed","retry":1}]}]}]},
{"title":"edit","specs":[{"file":"os.spec.ts","title":"Should save","tests":[{"expectedStatus":"passed","projectName":"chromium","results":[{"status":"failed","retry":0},{"status":"passed","retry":1}]}]}]}
]}]}`
		if err := json.Unmarshal([]byte(input), &report); err != nil {
			t.Fatal(err)
		}
		got, err := report.flakes()
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[0].Test != "os.spec.ts#os.spec.ts / create / Should save [chromium]" ||
			got[1].Test != "os.spec.ts#os.spec.ts / edit / Should save [chromium]" {
			t.Fatalf("suite identities lost: %+v", got)
		}
	})
	t.Run("Should deduplicate the same receipt while retaining distinct runs and jobs", func(t *testing.T) {
		t.Parallel()
		receipt := flakeReceipt{
			Suite:      "go",
			Test:       "p#TestFlaky",
			Job:        "shard-1",
			Run:        "42",
			SHA:        "abc",
			Attempt:    2,
			RunAttempt: "1",
		}
		other := receipt
		other.Job = "shard-2"
		next := receipt
		next.Run = "43"
		next.Failure = "db_test.go:30 context deadline exceeded"
		rare := receipt
		rare.Test = "p#TestA"
		body := renderFlakeCensus([]flakeReceipt{rare, receipt, receipt, other, next}, "compozy/compozy")
		if !strings.Contains(body, next.Failure) || strings.Index(body, rare.Test) < strings.Index(body, receipt.Test) {
			t.Fatal(body)
		}
		if !strings.Contains(body, "| go / p#TestFlaky | 3 |") || !strings.Contains(body, "actions/runs/43") {
			t.Fatal(body)
		}
	})
}

// Invariant: five complete, unretried E2E-023 samples are required; the 50 ms
// assertion moves to their medians without discarding a measured outlier.
func TestPerfCensusSamples(t *testing.T) {
	t.Parallel()
	t.Run("Should retain all five measurements and reject missing or retried samples", func(t *testing.T) {
		t.Parallel()
		sample := base64.StdEncoding.EncodeToString([]byte(`{"worstSwitchFrameMs":0,"worstPeerConvergenceTaskMs":73}`))
		testJSON := `{"expectedStatus":"passed","results":[{"status":"passed","retry":0,"attachments":[{"name":"perf-envelope","body":"` + sample + `"}]}]}`
		decode := func(input string) playwrightCensus {
			var report playwrightCensus
			if err := json.Unmarshal([]byte(input), &report); err != nil {
				t.Fatal(err)
			}
			return report
		}
		input := `{"suites":[{"specs":[{"title":"E2E-023: the 11-tab envelope @perf","tests":[` + strings.Join(
			[]string{testJSON, testJSON, testJSON, testJSON, testJSON},
			",",
		) + `]}]}]}`
		samples, err := decode(input).perfSamples(shellPerfBudget)
		if err != nil || len(samples) != 5 || samples[0]["worstPeerConvergenceTaskMs"] != 73 {
			t.Fatalf("samples=%+v err=%v", samples, err)
		}
		for _, tc := range []struct {
			name      string
			input     string
			wantError string
		}{
			{"Should reject a retried sample", strings.Replace(input, `"retry":0`, `"retry":1`, 1), "without retries"},
			{"Should reject a failed sample", strings.Replace(input, `"status":"passed"`, `"status":"failed"`, 1), "must pass its functional assertions"},
			{"Should reject a missing envelope", strings.Replace(input, `"perf-envelope"`, `"missing"`, 1), "missing performance envelope"},
			{"Should reject an incomplete sample count", strings.Replace(input, `,"tests":[`+testJSON+`,`, `,"tests":[`, 1), "got 4 performance samples, require 5"},
			{"Should reject missing measurements", strings.Replace(input, sample, base64.StdEncoding.EncodeToString([]byte(`{}`)), 1), "missing performance measurements"},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if _, err := decode(
					tc.input,
				).perfSamples(shellPerfBudget); err == nil ||
					!strings.Contains(err.Error(), tc.wantError) {
					t.Fatalf("expected %q, got %v", tc.wantError, err)
				}
			})
		}
	})
}

func TestPerfCensusJudgment(t *testing.T) {
	t.Parallel()
	specOf := func(t *testing.T, budget perfCensusBudget, values []float64) playwrightCensusSpec {
		t.Helper()
		spec := playwrightCensusSpec{Title: budget.Title + " @perf"}
		for _, value := range values {
			measured := map[string]float64{}
			for _, limit := range budget.Limits {
				measured[limit.Field] = value
			}
			envelope, err := json.Marshal(measured)
			if err != nil {
				t.Fatal(err)
			}
			spec.Tests = append(spec.Tests, playwrightCensusTest{
				ExpectedStatus: "passed",
				Results: []playwrightCensusResult{
					{
						Status: "passed",
						Attachments: []playwrightCensusAttachment{
							{Name: budget.Attachment, Body: base64.StdEncoding.EncodeToString(envelope)},
						},
					},
				},
			})
		}
		return spec
	}
	inBudget := []float64{0, 50, 0, 73, 0}
	for _, tc := range []struct {
		name       string
		shell      []float64
		worldMap   []float64
		wantErrors []string
	}{
		{"Should tolerate an isolated spike while retaining the 50ms median budget", inBudget, inBudget, nil},
		{
			"Should fail a majority breach of the unchanged budget",
			[]float64{0, 51, 51, 73, 0},
			inBudget,
			[]string{"E2E-023", "median switch=51ms exceeds 50ms, median peer=51ms exceeds 50ms"},
		},
		{
			"Should judge the pan and the opening of the map by their own budgets",
			inBudget,
			[]float64{0, 2900, 3001, 3100, 0},
			[]string{"PT-001", "median pan=2900ms exceeds 50ms"},
		},
		{
			"Should report the two tests when both fail",
			[]float64{60, 60, 60, 60, 60},
			[]float64{3001, 3001, 3001, 3001, 3001},
			[]string{"median switch=60ms", "median open=3001ms exceeds 3000ms"},
		},
		{"Should reject a report without the map samples", inBudget, nil, []string{"PT-001", "got 0 performance samples"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			report := playwrightCensus{
				Suites: []playwrightCensusSuite{
					{
						Specs: []playwrightCensusSpec{
							specOf(t, shellPerfBudget, tc.shell),
							specOf(t, mapPerfBudget, tc.worldMap),
						},
					},
				},
			}
			data, err := json.Marshal(report)
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(t.TempDir(), "playwright-perf.json")
			if err := os.WriteFile(file, data, 0o600); err != nil {
				t.Fatal(err)
			}
			err = TestPerfCensus(file)
			if len(tc.wantErrors) == 0 && err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.wantErrors {
				if err == nil || !strings.Contains(err.Error(), want) {
					t.Fatalf("judgment=%v want %q", err, want)
				}
			}
		})
	}
}

func TestCensusRecordsMultiPackageUnitSplitWeights(t *testing.T) {
	t.Parallel()

	t.Run(
		"Should record qualified unit split weights for session and daemon while preserving bare globaldb keys",
		func(t *testing.T) {
			t.Parallel()
			obs := newGoTestObservation()
			events := []gotestsumEvent{
				{Action: "start", Package: goUnitSplitSessionPkg},
				{Action: "run", Package: goUnitSplitSessionPkg, Test: "TestResumeInterruptedSession"},
				{Action: "pass", Package: goUnitSplitSessionPkg, Test: "TestResumeInterruptedSession", Elapsed: 18.5},
				{Action: "pass", Package: goUnitSplitSessionPkg, Elapsed: 800},
				{Action: "start", Package: goUnitSplitDaemonPkg},
				{Action: "run", Package: goUnitSplitDaemonPkg, Test: "TestNativeAgentCreate"},
				{Action: "pass", Package: goUnitSplitDaemonPkg, Test: "TestNativeAgentCreate", Elapsed: 6.2},
				{Action: "pass", Package: goUnitSplitDaemonPkg, Elapsed: 700},
				{Action: "start", Package: goSplitTestPackage},
				{Action: "run", Package: goSplitTestPackage, Test: "TestGlobalDBGuardClauses"},
				{Action: "pass", Package: goSplitTestPackage, Test: "TestGlobalDBGuardClauses", Elapsed: 1.8},
				{Action: "pass", Package: goSplitTestPackage, Elapsed: 500},
			}
			for _, ev := range events {
				obs.recordEvent(ev)
			}
			census := &goTestCensus{DefaultPackageSeconds: 1, DefaultSplitTestSeconds: 1}
			obs.applyTo(census)

			if _, exists := census.Packages[goUnitSplitSessionPkg]; exists {
				t.Fatalf("split package %s should not record aggregate package weight", goUnitSplitSessionPkg)
			}
			if _, exists := census.Packages[goUnitSplitDaemonPkg]; exists {
				t.Fatalf("split package %s should not record aggregate package weight", goUnitSplitDaemonPkg)
			}
			if got := census.unitSplitTestWeight(goUnitSplitSessionPkg, "TestResumeInterruptedSession"); got != 18.5 {
				t.Fatalf("session split weight = %v, want 18.5", got)
			}
			if got := census.unitSplitTestWeight(goUnitSplitDaemonPkg, "TestNativeAgentCreate"); got != 6.2 {
				t.Fatalf("daemon split weight = %v, want 6.2", got)
			}
			if got := census.unitSplitTestWeight(goSplitTestPackage, "TestGlobalDBGuardClauses"); got != 1.8 {
				t.Fatalf("globaldb legacy bare split weight = %v, want 1.8", got)
			}
		},
	)
}
