package speccycle

import (
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	maxParts       = 60
	planProposed   = "proposed"
	planAccepted   = "accepted"
	integrating    = "integrating"
	checkPending   = "pending"
	checkPassed    = "passed"
	checkSkipped   = "skipped"
	partBlocked    = "blocked"
	partRepairing  = "repairing"
	partIntegrated = "integrated"
)

var (
	planDependencyRange = regexp.MustCompile(`S([0-9]+)\s*[-–—]\s*S([0-9]+)`)
	partID              = regexp.MustCompile(`^S[0-9]{1,10}$`)
	sessionID           = regexp.MustCompile(`^sess-[a-zA-Z0-9-]{1,80}$`)
)

type partPlan struct {
	ID, Layer, Title, Refs string
	Dependencies           []string
	Tests                  string
	TestsKnown             bool
	TestsPresent           bool
	TestsUnknown           bool
}

type partRun struct {
	Session, Worktree, Source, Integrated, State, Reason string
}

type reviewerRun struct {
	Session, Path, State string
}

type repair struct {
	From, Part, Reason string
	At                 time.Time
}

type milestone struct {
	Label, State string
}

type checkpoint struct {
	Owner, Worktree, Branch, Plan, Delivery, DeliveryHead string
	PR                                                    int
	Budget                                                float64
	Parts                                                 map[string]partRun
	Reviewers                                             []reviewerRun
	Repairs                                               []repair
	Overlaps                                              []overlap
	Journeys                                              []milestone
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
			for i := range plan {
				if plan[i].ID == id {
					for j, name := range header {
						if strings.Contains(strings.ToLower(name), "test") && j < len(fields) {
							addPlanTests(&plan[i], fields[j])
						}
					}
				}
			}
			continue
		}
		if seen[id] || layer == "" || title == "" || len(plan) == maxParts {
			complete = false
			continue
		}
		seen[id] = true
		part := partPlan{ID: id, Layer: clip(layer), Title: clip(title), Refs: clip(column("Spec refs"))}
		for j, name := range header {
			if strings.Contains(strings.ToLower(name), "test") && j < len(fields) {
				addPlanTests(&part, fields[j])
			}
		}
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
	waves := planWaves(plan)
	for i := range plan {
		part := &plan[i]
		part.Dependencies = slices.DeleteFunc(part.Dependencies, func(dep string) bool {
			bad := !seen[dep] || waves[part.ID] <= waves[dep]
			complete = complete && !bad
			return bad
		})
	}
	return plan, complete && len(plan) > 0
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

func parseCheckpoint(data string) checkpoint {
	run := checkpoint{Parts: make(map[string]partRun)}
	for line := range strings.SplitSeq(data, "\n") {
		line, ok := strings.CutPrefix(strings.TrimSpace(line), "- ")
		if !ok {
			continue
		}
		first, _, _ := strings.Cut(line, "|")
		if partID.MatchString(strings.TrimSpace(first)) {
			fields := splitFields(line)
			_, exists := run.Parts[fields[0]]
			if len(fields) >= 2 && (exists || len(run.Parts) < 2*maxParts) {
				run.Parts[fields[0]] = parsePartRun(fields[1:])
			}
			continue
		}
		if key, value, keyed := strings.Cut(line, ": "); keyed {
			run.parseField(key, value)
		}
	}
	return run
}

func (run *checkpoint) parseField(key, value string) {
	fields := splitFields(value)
	switch key {
	case "Owner":
		run.Owner = value
	case "Integration":
		worktree, branch, _ := strings.Cut(value, ", branch ")
		run.Worktree, _ = strings.CutPrefix(worktree, "worktree ")
		if len(branch) <= 255 {
			run.Branch = branch
		}
	case "Plan":
		if value == planProposed || value == planAccepted {
			run.Plan = value
		}
	case "PR":
		if number, err := strconv.Atoi(value); err == nil && number > 0 {
			run.PR = number
		}
	case "Budget tokens":
		budget, err := strconv.ParseUint(value, 10, 53)
		if err == nil {
			run.Budget = float64(budget)
		}
	case "Delivery":
		if len(fields) == 2 {
			run.Delivery, run.DeliveryHead = fields[0], strings.TrimPrefix(fields[1], "head ")
		}
	case reviewerLabel:
		run.parseReviewer(fields)
	case "Repair":
		run.parseRepair(fields)
	case "Journey":
		run.parseJourney(fields)
	case "Overlap":
		if len(run.Overlaps) < maxParts {
			if item, ok := parseOverlap(fields); ok {
				run.Overlaps = append(run.Overlaps, item)
			}
		}
	}
}

func (run *checkpoint) parseJourney(fields []string) {
	if len(fields) == 2 && len(run.Journeys) < maxParts &&
		slices.Contains([]string{checkPending, running, checkPassed, failed, checkSkipped}, fields[1]) {
		run.Journeys = append(run.Journeys, milestone{Label: clip(fields[0]), State: fields[1]})
	}
}

func (run *checkpoint) parseReviewer(fields []string) {
	if len(fields) != 3 || !sessionID.MatchString(fields[0]) {
		return
	}
	reviewer := reviewerRun{
		Session: fields[0], Path: strings.TrimPrefix(fields[1], "findings "), State: fields[2],
	}
	index := slices.IndexFunc(run.Reviewers, func(r reviewerRun) bool { return r.Session == reviewer.Session })
	if index >= 0 {
		run.Reviewers[index] = reviewer
	} else if len(run.Reviewers) < maxParts {
		run.Reviewers = append(run.Reviewers, reviewer)
	}
}

func (run *checkpoint) parseRepair(fields []string) {
	if len(fields) != 4 || len(run.Repairs) == maxParts || !partID.MatchString(fields[1]) ||
		!slices.Contains([]string{combineStage, reviewTab, shipStage}, fields[0]) {
		return
	}
	if at, err := time.Parse(time.RFC3339, fields[2]); err == nil {
		run.Repairs = append(run.Repairs, repair{From: fields[0], Part: fields[1], At: at, Reason: clip(fields[3])})
	}
}

func parsePartRun(fields []string) partRun {
	var item partRun
	if sessionID.MatchString(fields[0]) {
		item.Session = fields[0]
	}
	for _, field := range fields[1:] {
		kind, value, _ := strings.Cut(field, " ")
		switch kind {
		case "worktree":
			item.Worktree = clip(value)
		case "source":
			item.Source = clip(value)
		case partIntegrated:
			item.Integrated, item.State = clip(value), partIntegrated
		case "dispatched", running, integrating, partBlocked, failed, partRepairing:
			item.State, item.Reason = kind, clip(value)
		}
	}
	return item
}

type overlap struct {
	Path, Part, State string
	First, Last       int64
}

const overlapOpen = "open"

func parseOverlap(values []string) (overlap, bool) {
	if len(values) != 4 || !filepath.IsLocal(values[0]) || !partID.MatchString(values[1]) ||
		(values[3] != overlapOpen && values[3] != "resolved") {
		return overlap{}, false
	}
	first, last, _ := strings.Cut(values[2], "-")
	from, fromErr := strconv.ParseInt(first, 10, 32)
	to, toErr := strconv.ParseInt(last, 10, 32)
	return overlap{Path: clip(values[0]), Part: values[1], State: values[3], First: from, Last: to},
		fromErr == nil && toErr == nil && from > 0 && to >= from
}

func splitFields(line string) []string {
	fields := strings.Split(line, "|")
	for i := range fields {
		fields[i] = strings.TrimSpace(fields[i])
	}
	return fields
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
