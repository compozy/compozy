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
	lane           string
	packages       map[string]float64
	splitTests     map[string]float64
	subtests       map[string]*subtestState
	cachedPackages map[string]bool
}

type subtestState struct {
	seconds   float64
	active    bool
	running   bool
	parallel  bool
	completed bool
	parents   []string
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
		packages:       make(map[string]float64),
		splitTests:     make(map[string]float64),
		subtests:       make(map[string]*subtestState),
		cachedPackages: make(map[string]bool),
	}
}

func (o *goTestObservation) readGotestsumJSONFile(path string) error {
	clear(o.subtests)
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
		o.clearSubtestPrefix(event.Package + "#")
	case "output":
		if isCachedPackageOutput(event.Output) {
			o.cachedPackages[event.Package] = true
		}
	case "pass", "fail":
		cached := o.cachedPackages[event.Package]
		delete(o.cachedPackages, event.Package)
		o.clearSubtestPrefix(event.Package + "#")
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

func (o *goTestObservation) subtest(key string) *subtestState {
	state, ok := o.subtests[key]
	if !ok {
		state = &subtestState{}
		o.subtests[key] = state
	}
	return state
}

// Go excludes parallel children from a parent's elapsed time. Roll up nested
// subtests bottom-up without double-counting sequential parents, then divide
// combined child work by the lane's parallelism as a lower bound on suite cost.
func (o *goTestObservation) recordSplitTest(event gotestsumEvent, keyPrefix string) {
	fullKey := event.Package + "#" + event.Test
	lastSlash := strings.LastIndex(event.Test, "/")
	switch event.Action {
	case "pause":
		state := o.subtest(fullKey)
		state.running = false
		if lastSlash >= 0 {
			state.parallel = true
		}
		return
	case "cont":
		if state := o.subtests[fullKey]; state != nil && state.active {
			state.running = true
		}
		return
	}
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
		o.subtests[fullKey] = &subtestState{active: true, running: true}
	case "skip":
		o.clearTestSubtests(fullKey)
	case "pass", "fail":
		var subSeconds float64
		if state := o.subtests[fullKey]; state != nil {
			subSeconds = state.seconds
		}
		seconds := max(event.Elapsed, subSeconds/goUnitTestParallelism)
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
		parents := o.resolveSubtestParents(event.Package, event.Test, lastSlash)
		o.subtests[fullKey] = &subtestState{active: true, running: true, parents: parents}
	case "skip":
		delete(o.subtests, fullKey)
	case "pass", "fail":
		state := o.subtest(fullKey)
		wasParallel, subSeconds, candidates := state.parallel, state.seconds, state.parents
		*state = subtestState{completed: true}
		effective := max(event.Elapsed, subSeconds)
		if parentKey, ok := o.finishSubtestParent(candidates, event, lastSlash, wasParallel, subSeconds); ok {
			o.subtest(parentKey).seconds += effective
		}
	}
}

// Go allows literal slashes inside a single t.Run name. Resolve candidate
// parents from the active run tree: prefer maximal running (unpaused) ancestors
// so paused slash-prefix siblings cannot steal work, while retaining concurrent
// sibling candidates when names collide at run time.
func (o *goTestObservation) resolveSubtestParents(packagePath, testName string, lastSlash int) []string {
	candidates := o.matchingPrefixAncestors(packagePath, testName, lastSlash, true)
	if len(candidates) == 0 {
		candidates = o.matchingPrefixAncestors(packagePath, testName, lastSlash, false)
	}
	if len(candidates) == 0 {
		return []string{packagePath + "#" + testName[:lastSlash]}
	}
	if len(candidates) == 1 {
		return candidates
	}
	ancestors := make(map[string]map[string]struct{}, len(candidates))
	for _, candidate := range candidates {
		ancestors[candidate] = o.subtestAncestors(candidate)
	}
	maximal := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		dominated := false
		for _, other := range candidates {
			if _, isAnc := ancestors[other][candidate]; other != candidate && isAnc {
				dominated = true
				break
			}
		}
		if !dominated {
			maximal = append(maximal, candidate)
		}
	}
	if len(maximal) == 0 {
		return candidates[:1]
	}
	return maximal
}

func (o *goTestObservation) matchingPrefixAncestors(pkg, test string, lastSlash int, runningOnly bool) []string {
	var matched []string
	for idx := lastSlash; idx >= 0; idx = strings.LastIndex(test[:idx], "/") {
		candidate := pkg + "#" + test[:idx]
		if state := o.subtests[candidate]; state != nil &&
			((runningOnly && state.running) || (!runningOnly && state.active)) {
			matched = append(matched, candidate)
		}
	}
	return matched
}

func (o *goTestObservation) finishSubtestParent(
	candidates []string, event gotestsumEvent, lastSlash int, wasParallel bool, subSeconds float64,
) (string, bool) {
	if len(candidates) == 0 {
		parentKey := event.Package + "#" + event.Test[:lastSlash]
		if state := o.subtests[parentKey]; state != nil && state.completed {
			return "", false
		}
		return parentKey, true
	}
	active := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		if state := o.subtests[candidate]; state != nil && state.active {
			active = append(active, candidate)
		}
	}
	if len(active) == 1 {
		return active[0], true
	}
	if len(active) == 0 {
		if matched := o.matchingPrefixAncestors(event.Package, event.Test, lastSlash, false); len(matched) > 0 {
			return matched[0], true
		}
		if len(candidates) == 1 {
			if state := o.subtests[candidates[0]]; state == nil || !state.completed {
				return candidates[0], true
			}
		}
		return "", false
	}
	// Multiple concurrent slash-prefix siblings remain active, so go test -json
	// cannot prove which sibling spawned this child. A sequential child is already
	// in its parent's Elapsed; roll parallel work up to their deepest common active
	// ancestor so neither sibling's Elapsed drops it.
	if !wasParallel && subSeconds <= event.Elapsed {
		return "", false
	}
	return o.commonActiveAncestor(active)
}

func (o *goTestObservation) subtestAncestors(key string) map[string]struct{} {
	visited := make(map[string]struct{})
	state := o.subtests[key]
	if state == nil {
		return visited
	}
	stack := append([]string(nil), state.parents...)
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if _, seen := visited[current]; seen {
			continue
		}
		visited[current] = struct{}{}
		if parent := o.subtests[current]; parent != nil {
			stack = append(stack, parent.parents...)
		}
	}
	return visited
}

func (o *goTestObservation) commonActiveAncestor(keys []string) (string, bool) {
	shared := o.subtestAncestors(keys[0])
	for _, other := range keys[1:] {
		otherAncestors := o.subtestAncestors(other)
		for ancestor := range shared {
			if _, ok := otherAncestors[ancestor]; !ok {
				delete(shared, ancestor)
			}
		}
	}
	best := ""
	for candidate := range shared {
		if state := o.subtests[candidate]; state != nil && state.active && len(candidate) > len(best) {
			best = candidate
		}
	}
	return best, best != ""
}

func (o *goTestObservation) clearTestSubtests(rootKey string) {
	delete(o.subtests, rootKey)
	o.clearSubtestPrefix(rootKey + "/")
}

func (o *goTestObservation) clearSubtestPrefix(prefix string) {
	for key := range o.subtests {
		if strings.HasPrefix(key, prefix) {
			delete(o.subtests, key)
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
