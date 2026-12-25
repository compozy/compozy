//go:build mage

package main

import "strings"

type subtestState struct {
	// includedSeconds accumulates child work whose wall time is already inside
	// this node's Elapsed (sequential children and their descendants).
	includedSeconds float64
	// exclusiveParSeconds accumulates direct t.Parallel() children whose work
	// runs after this node's timer stops.
	exclusiveParSeconds float64
	active              bool
	running             bool
	parallel            bool
	completed           bool
	parents             []string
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
		state.parallel = true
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
		var seconds float64
		scaledByParallelism := false
		if state := o.subtests[fullKey]; state != nil {
			if state.parallel {
				// Top-level t.Parallel() tests share the same -parallel slot pool as
				// parallel subtests; divide both by parallelism so single-leaf parallel
				// tests and parallel-subtest wrappers stay on the same wall-time scale.
				own := max(event.Elapsed, state.includedSeconds)
				seconds = (own + state.exclusiveParSeconds) / goUnitTestParallelism
				scaledByParallelism = true
			} else {
				subTotal := state.includedSeconds + state.exclusiveParSeconds
				parEstimate := subTotal / goUnitTestParallelism
				if parEstimate > event.Elapsed {
					seconds = parEstimate
					scaledByParallelism = true
				} else {
					seconds = event.Elapsed
				}
			}
		} else {
			seconds = event.Elapsed
		}
		o.clearTestSubtests(fullKey)
		if seconds > 0 {
			o.stageSplitTest(event.Package, keyPrefix+event.Test, seconds, scaledByParallelism)
		}
	}
}

func (o *goTestObservation) recordSubtest(event gotestsumEvent, fullKey string, lastSlash int) {
	switch event.Action {
	case "run":
		parents := o.resolveSubtestParents(event.Package, event.Test, lastSlash)
		o.subtests[fullKey] = &subtestState{active: true, running: true, parents: parents}
	case "skip":
		o.completeSubtest(event, fullKey, lastSlash, true)
	case "pass", "fail":
		o.completeSubtest(event, fullKey, lastSlash, false)
	}
}

func (o *goTestObservation) completeSubtest(event gotestsumEvent, fullKey string, lastSlash int, skipped bool) {
	state := o.subtests[fullKey]
	if state == nil {
		if skipped {
			return
		}
		state = o.subtest(fullKey)
	}
	wasParallel := state.parallel
	subIncluded, subExclusive, candidates := state.includedSeconds, state.exclusiveParSeconds, state.parents
	*state = subtestState{completed: true}
	if skipped && subIncluded <= 0 && subExclusive <= 0 {
		return
	}
	ownIncluded := max(event.Elapsed, subIncluded)
	if skipped {
		ownIncluded = subIncluded
	}
	totalWork := ownIncluded + subExclusive
	parentKey, ambiguous, ok := o.finishSubtestParent(candidates, event, lastSlash, wasParallel, subExclusive)
	if !ok {
		return
	}
	parent := o.subtest(parentKey)
	if wasParallel {
		parent.exclusiveParSeconds += totalWork
		return
	}
	if ambiguous {
		parent.exclusiveParSeconds += subExclusive
		return
	}
	// A parent blocks until its sequential child and all of that child's
	// descendants finish, so the parent's Elapsed already includes the waiting
	// wall time; fold totalWork into includedSeconds to prevent double-counting.
	parent.includedSeconds += totalWork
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
	candidates []string, event gotestsumEvent, lastSlash int, wasParallel bool, subPar float64,
) (string, bool, bool) {
	if len(candidates) == 0 {
		parentKey := event.Package + "#" + event.Test[:lastSlash]
		if state := o.subtests[parentKey]; state != nil && state.completed {
			return "", false, false
		}
		return parentKey, false, true
	}
	active := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		if state := o.subtests[candidate]; state != nil && state.active {
			active = append(active, candidate)
		}
	}
	if len(active) == 1 {
		return active[0], false, true
	}
	if len(active) == 0 {
		if matched := o.matchingPrefixAncestors(event.Package, event.Test, lastSlash, false); len(matched) > 0 {
			return matched[0], false, true
		}
		if len(candidates) == 1 {
			if state := o.subtests[candidates[0]]; state == nil || !state.completed {
				return candidates[0], false, true
			}
		}
		return "", false, false
	}
	// Multiple concurrent slash-prefix siblings remain active, so go test -json
	// cannot prove which sibling spawned this child. Sequential work is already in
	// its parent's Elapsed; roll parallel work up to their deepest common active
	// ancestor so completion order never alters the total.
	if !wasParallel && subPar <= 0 {
		return "", true, false
	}
	parentKey, ok := o.commonActiveAncestor(active)
	return parentKey, true, ok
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
