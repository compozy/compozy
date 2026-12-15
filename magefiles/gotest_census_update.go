//go:build mage

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// TestCensusUpdate folds gotestsum JSON files (`--jsonfile`, one test2json
// event per line) from jsonDir into the committed shard census. Values observed
// in the input replace existing entries; entries not observed keep their
// record while their source exists, and defaults become the medians of the merged maps.
func TestCensusUpdate(jsonDir string) error {
	census, err := loadGoTestCensus(goTestCensusPath)
	if err != nil {
		return err
	}
	if census == nil {
		census = &goTestCensus{DefaultPackageSeconds: 1, DefaultSplitTestSeconds: 1}
	}
	var files []string
	err = filepath.WalkDir(jsonDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("find gotestsum JSON files in %q: %w", jsonDir, err)
	}
	if len(files) == 0 {
		return fmt.Errorf("no gotestsum JSON files found in %q", jsonDir)
	}
	slices.Sort(files)
	target := census
	lane := os.Getenv("COMPOZY_CENSUS_LANE")
	if lane != "" && lane != "unit" && lane != "integration" {
		return fmt.Errorf("unknown census lane %q", lane)
	}
	if lane == "integration" {
		if census.Integration == nil {
			census.Integration = &goTestCensus{}
		}
		target = census.Integration
	}
	observed := newGoTestObservation()
	observed.lane = lane
	for _, file := range files {
		if err := observed.readGotestsumJSONFile(file); err != nil {
			return err
		}
	}
	observed.applyTo(target)
	target.SourceRun = os.Getenv("CENSUS_RUN_ID")
	if err := target.pruneMissingSource("."); err != nil {
		return err
	}
	data, err := json.MarshalIndent(census, "", "  ")
	if err != nil {
		return fmt.Errorf("encode go test census: %w", err)
	}
	if err := os.WriteFile(goTestCensusPath, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("write go test census %q: %w", goTestCensusPath, err)
	}
	fmt.Printf(
		"Updated %s from %d files: %d packages, %d split tests\n",
		goTestCensusPath,
		len(files),
		len(target.Packages),
		len(target.SplitTests),
	)
	return nil
}

type goTestObservation struct {
	lane              string
	packages          map[string]float64
	splitTests        map[string]float64
	subtestSeconds    map[string]float64
	completedSubtests map[string]struct{}
	activeSubtests    map[string]struct{}
	runningSubtests   map[string]struct{}
	subtestParents    map[string]string
	cachedPackages    map[string]bool
}

type gotestsumEvent struct {
	Action  string  `json:"Action"`
	Package string  `json:"Package"`
	Test    string  `json:"Test"`
	Output  string  `json:"Output"`
	Elapsed float64 `json:"Elapsed"`
}

func newGoTestObservation() *goTestObservation {
	return &goTestObservation{
		packages:          make(map[string]float64),
		splitTests:        make(map[string]float64),
		subtestSeconds:    make(map[string]float64),
		completedSubtests: make(map[string]struct{}),
		activeSubtests:    make(map[string]struct{}),
		runningSubtests:   make(map[string]struct{}),
		subtestParents:    make(map[string]string),
		cachedPackages:    make(map[string]bool),
	}
}

func (o *goTestObservation) readGotestsumJSONFile(path string) error {
	clear(o.subtestSeconds)
	clear(o.completedSubtests)
	clear(o.activeSubtests)
	clear(o.runningSubtests)
	clear(o.subtestParents)
	clear(o.cachedPackages)
	file, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open gotestsum JSON file %q: %w", path, err)
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		event := gotestsumEvent{}
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			return fmt.Errorf("decode gotestsum event in %q: %w", path, err)
		}
		o.recordEvent(event)
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("scan gotestsum JSON file %q: %w", path, err)
	}
	return nil
}

func (o *goTestObservation) recordEvent(event gotestsumEvent) {
	if event.Test == "" {
		o.recordPackageEvent(event)
		return
	}
	if o.lane == "integration" {
		o.recordSplitTest(event, event.Package+"#")
		return
	}
	if event.Package == goSplitTestPackage {
		o.recordSplitTest(event, "")
	}
}

func (o *goTestObservation) recordPackageEvent(event gotestsumEvent) {
	switch event.Action {
	case "start":
		delete(o.cachedPackages, event.Package)
		o.clearPackageSubtests(event.Package)
	case "output":
		if isCachedPackageOutput(event.Output) {
			o.cachedPackages[event.Package] = true
		}
	case "pass", "fail":
		cached := o.cachedPackages[event.Package]
		delete(o.cachedPackages, event.Package)
		o.clearPackageSubtests(event.Package)
		if cached || event.Elapsed <= 0 {
			return
		}
		if o.lane != "integration" && event.Package == goSplitTestPackage {
			return
		}
		o.packages[event.Package] = max(o.packages[event.Package], event.Elapsed)
	}
}

func isCachedPackageOutput(output string) bool {
	return strings.HasPrefix(output, "ok") && strings.Contains(output, "\t(cached)")
}

// Go excludes parallel children from a parent's elapsed time. Roll up nested
// subtests bottom-up without double-counting sequential parents, then divide
// combined child work by the lane's parallelism as a lower bound on suite cost.
func (o *goTestObservation) recordSplitTest(event gotestsumEvent, keyPrefix string) {
	fullKey := event.Package + "#" + event.Test
	switch event.Action {
	case "pause":
		delete(o.runningSubtests, fullKey)
		return
	case "cont":
		if _, active := o.activeSubtests[fullKey]; active {
			o.runningSubtests[fullKey] = struct{}{}
		}
		return
	}
	lastSlash := strings.LastIndex(event.Test, "/")
	if lastSlash < 0 {
		o.recordTopLevelSplitTest(event, fullKey, keyPrefix)
		return
	}
	o.recordSubtest(event, fullKey, lastSlash)
}

func (o *goTestObservation) recordTopLevelSplitTest(event gotestsumEvent, fullKey, keyPrefix string) {
	switch event.Action {
	case "run":
		o.clearTestSubtests(fullKey)
		o.activeSubtests[fullKey] = struct{}{}
		o.runningSubtests[fullKey] = struct{}{}
	case "skip":
		o.clearTestSubtests(fullKey)
	case "pass", "fail":
		seconds := max(event.Elapsed, o.subtestSeconds[fullKey]/goUnitTestParallelism)
		o.clearTestSubtests(fullKey)
		if seconds > 0 {
			targetKey := keyPrefix + event.Test
			o.splitTests[targetKey] = max(o.splitTests[targetKey], seconds)
		}
	}
}

func (o *goTestObservation) recordSubtest(event gotestsumEvent, fullKey string, lastSlash int) {
	switch event.Action {
	case "run":
		o.subtestParents[fullKey] = o.resolveSubtestParent(event.Package, event.Test, lastSlash)
		o.activeSubtests[fullKey] = struct{}{}
		o.runningSubtests[fullKey] = struct{}{}
	case "skip":
		delete(o.activeSubtests, fullKey)
		delete(o.runningSubtests, fullKey)
		delete(o.subtestParents, fullKey)
		delete(o.subtestSeconds, fullKey)
	case "pass", "fail":
		delete(o.activeSubtests, fullKey)
		delete(o.runningSubtests, fullKey)
		parentKey, tracked := o.subtestParents[fullKey]
		delete(o.subtestParents, fullKey)
		if !tracked {
			parentKey = event.Package + "#" + event.Test[:lastSlash]
		}
		if _, alreadyCompleted := o.completedSubtests[parentKey]; alreadyCompleted {
			return
		}
		effective := max(event.Elapsed, o.subtestSeconds[fullKey])
		delete(o.subtestSeconds, fullKey)
		o.completedSubtests[fullKey] = struct{}{}
		o.subtestSeconds[parentKey] += effective
	}
}

// Go allows literal slashes inside a single t.Run name. Resolve a subtest's
// parent from the active run tree: prefer the nearest currently-running
// (unpaused) ancestor so a paused parallel sibling whose name is a slash prefix
// cannot steal a sibling's timing, falling back to any active ancestor and
// finally the syntactic prefix for synthetic streams without run events.
func (o *goTestObservation) resolveSubtestParent(packagePath, testName string, lastSlash int) string {
	var activeFallback string
	for idx := lastSlash; idx >= 0; idx = strings.LastIndex(testName[:idx], "/") {
		candidate := packagePath + "#" + testName[:idx]
		if _, running := o.runningSubtests[candidate]; running {
			return candidate
		}
		if activeFallback == "" {
			if _, active := o.activeSubtests[candidate]; active {
				activeFallback = candidate
			}
		}
	}
	if activeFallback != "" {
		return activeFallback
	}
	return packagePath + "#" + testName[:lastSlash]
}

func (o *goTestObservation) clearTestSubtests(rootKey string) {
	delete(o.subtestSeconds, rootKey)
	delete(o.completedSubtests, rootKey)
	delete(o.activeSubtests, rootKey)
	delete(o.runningSubtests, rootKey)
	delete(o.subtestParents, rootKey)
	prefix := rootKey + "/"
	deletePrefixedKeys(o.subtestSeconds, prefix)
	deletePrefixedKeys(o.completedSubtests, prefix)
	deletePrefixedKeys(o.activeSubtests, prefix)
	deletePrefixedKeys(o.runningSubtests, prefix)
	deletePrefixedKeys(o.subtestParents, prefix)
}

func (o *goTestObservation) clearPackageSubtests(packagePath string) {
	prefix := packagePath + "#"
	deletePrefixedKeys(o.subtestSeconds, prefix)
	deletePrefixedKeys(o.completedSubtests, prefix)
	deletePrefixedKeys(o.activeSubtests, prefix)
	deletePrefixedKeys(o.runningSubtests, prefix)
	deletePrefixedKeys(o.subtestParents, prefix)
}

func deletePrefixedKeys[V any](entries map[string]V, prefix string) {
	for key := range entries {
		if strings.HasPrefix(key, prefix) {
			delete(entries, key)
		}
	}
}

func (o *goTestObservation) applyTo(census *goTestCensus) {
	if census.Packages == nil {
		census.Packages = make(map[string]float64, len(o.packages))
	}
	if census.SplitTests == nil {
		census.SplitTests = make(map[string]float64, len(o.splitTests))
	}
	for name, seconds := range o.packages {
		census.Packages[name] = roundCensusSeconds(seconds)
	}
	for name, seconds := range o.splitTests {
		census.SplitTests[name] = roundCensusSeconds(seconds)
	}
	census.DefaultPackageSeconds = censusMedian(census.Packages, census.DefaultPackageSeconds)
	census.DefaultSplitTestSeconds = censusMedian(census.SplitTests, census.DefaultSplitTestSeconds)
}

func censusMedian(values map[string]float64, fallback float64) float64 {
	if len(values) == 0 {
		return max(fallback, goTestCensusMinimumWeight)
	}
	ordered := make([]float64, 0, len(values))
	for _, value := range values {
		ordered = append(ordered, value)
	}
	slices.Sort(ordered)
	return max(roundCensusSeconds(ordered[len(ordered)/2]), goTestCensusMinimumWeight)
}

func roundCensusSeconds(seconds float64) float64 {
	return math.Round(seconds*100) / 100
}

// pruneMissingSource checks source files across build tags so platform-specific
// packages retain their measured weights when the updater runs on another OS.
func (c *goTestCensus) pruneMissingSource(root string) error {
	for packagePath := range c.Packages {
		relative, local := strings.CutPrefix(packagePath, compozyModulePath)
		if !local {
			continue
		}
		files, err := filepath.Glob(filepath.Join(root, relative, "*.go"))
		if err != nil {
			return fmt.Errorf("find census package sources %q: %w", packagePath, err)
		}
		if len(files) == 0 {
			delete(c.Packages, packagePath)
		}
	}
	// Parse each package once, even when every integration test has a weight.
	sourceTests := make(map[string]map[string]struct{})
	for key := range c.SplitTests {
		packagePath, testName, qualified := strings.Cut(key, "#")
		if !qualified {
			packagePath, testName = goSplitTestPackage, key
		}
		tests, loaded := sourceTests[packagePath]
		if !loaded {
			files, err := filepath.Glob(
				filepath.Join(root, strings.TrimPrefix(packagePath, compozyModulePath), "*_test.go"),
			)
			if err != nil {
				return fmt.Errorf("find census sources %q: %w", packagePath, err)
			}
			tests = make(map[string]struct{})
			for _, file := range files {
				names, err := topLevelTestsInFile(file)
				if err != nil {
					return err
				}
				for _, name := range names {
					tests[name] = struct{}{}
				}
			}
			sourceTests[packagePath] = tests
		}
		if _, exists := tests[testName]; !exists {
			delete(c.SplitTests, key)
		}
	}
	c.DefaultPackageSeconds = censusMedian(c.Packages, c.DefaultPackageSeconds)
	c.DefaultSplitTestSeconds = censusMedian(c.SplitTests, c.DefaultSplitTestSeconds)
	return nil
}
