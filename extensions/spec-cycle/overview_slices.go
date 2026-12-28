package speccycle

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	maxParts = 60
)

var (
	planDependencyRange = regexp.MustCompile(`S([0-9]+)\s*[-–—]\s*S([0-9]+)`)
	partID              = regexp.MustCompile(`^S[0-9]{1,10}$`)
)

type partPlan struct {
	ID, Layer, Title string
	Dependencies     []string
	Tests            string
	TestsKnown       bool
	TestsPresent     bool
	TestsUnknown     bool
}

func parsePlan(data string) ([]partPlan, bool) {
	var plan []partPlan
	var header []string
	seen := make(map[string]bool)
	complete := true
	for line := range strings.SplitSeq(data, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "|") {
			continue
		}
		fields := splitPlanFields(strings.Trim(strings.TrimSpace(line), "|"))
		if len(fields) != 0 && fields[0] == "Slice" {
			header = fields
			continue
		}
		column := func(name string) string {
			index := slices.Index(header, name)
			if index >= 0 && index < len(fields) {
				return fields[index]
			}
			return ""
		}
		id := column("Slice")
		if !partID.MatchString(id) {
			continue
		}
		layer, title := column("Layer"), column("Scope")
		if slices.Index(header, "Layer") < 0 && slices.Index(header, "Scope") < 0 {
			mergePlanTestColumns(plan, id, header, fields)
			continue
		}
		if seen[id] || layer == "" || title == "" || len(plan) == maxParts {
			complete = false
			continue
		}
		seen[id] = true
		part := partPlan{ID: id, Layer: clip(layer), Title: clip(title)}
		readPlanTestColumns(&part, header, fields)
		if !part.TestsPresent && len(overviewIDs(column("Spec refs"))) > 0 {
			part.Tests = column("Spec refs")
			counts := overviewTestCount(overviewIDs(part.Tests))
			part.TestsKnown = counts.Unit+counts.Integration+counts.EndToEnd > 0
		}
		dependencies, valid := parsePlanDependencies(column("Depends on"))
		part.Dependencies = dependencies
		complete = complete && valid
		plan = append(plan, part)
	}
	return plan, validatePlanDependencies(plan, seen, complete)
}

func parsePlanDependencies(value string) ([]string, bool) {
	value = planDependencyRange.ReplaceAllStringFunc(value, func(token string) string {
		parts := planDependencyRange.FindStringSubmatch(token)
		first, firstErr := strconv.Atoi(parts[1])
		last, lastErr := strconv.Atoi(parts[2])
		if len(parts[1]) > 10 || len(parts[2]) > 10 || firstErr != nil || lastErr != nil || first < 1 || last < first ||
			last-first >= maxParts {
			return token
		}
		var expanded []string
		for offset := 0; offset < last-first+1; offset++ {
			i := first + offset
			expanded = append(expanded, "S"+strconv.Itoa(i))
		}
		return strings.Join(expanded, ",")
	})
	var dependencies []string
	seen := make(map[string]bool)
	valid := true
	for dep := range strings.FieldsFuncSeq(value, func(r rune) bool {
		return r == ',' || r == ';' || r == '`' || unicode.IsSpace(r)
	}) {
		if slices.Contains([]string{"none", "-", "—", "n/a"}, strings.ToLower(dep)) {
			continue
		}
		if !partID.MatchString(dep) || seen[dep] {
			valid = false
			continue
		}
		seen[dep] = true
		dependencies = append(dependencies, dep)
	}
	return dependencies, valid
}

// The topological waves are also used to discard edges from malformed cyclic tables.
func planWaves(plan []partPlan) map[string]int {
	depth := make(map[string]int, len(plan))
	for range plan {
		before := len(depth)
		for _, part := range plan {
			if depth[part.ID] != 0 {
				continue
			}
			wave := 1
			for _, dep := range part.Dependencies {
				if depth[dep] == 0 {
					wave = 0
					break
				}
				wave = max(wave, depth[dep]+1)
			}
			if wave > 0 {
				depth[part.ID] = wave
			}
		}
		if len(depth) == before {
			break
		}
	}
	return depth
}

func clip(value string) string {
	const limit = 280
	if len(value) <= limit {
		return value
	}
	for i := range value {
		if i >= limit-4 {
			return value[:i] + "…"
		}
	}
	return value
}

func validatePlanDependencies(plan []partPlan, seen map[string]bool, complete bool) bool {
	waves := planWaves(plan)
	for i := range plan {
		part := &plan[i]
		part.Dependencies = slices.DeleteFunc(part.Dependencies, func(dep string) bool {
			bad := !seen[dep] || waves[part.ID] <= waves[dep]
			complete = complete && !bad
			return bad
		})
	}
	return complete && len(plan) > 0
}
