package speccycle

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/sdk/go/contracts"
)

const (
	findingBlocker  = "blocker"
	findingOpen     = "open"
	findingSentBack = "sent_back"
	findingFixed    = "fixed"
	findingVerified = "verified"
)

var (
	findingLine = regexp.MustCompile(
		`^(?:[-*] |##+ )([[:alnum:]_.-]+)(?: \[(open|sent_back|fixed|verified)\])?(?::| \|)\s*(.+)$`,
	)
	findingLocation = regexp.MustCompile("([A-Za-z0-9_./-]+):([0-9]+)(?:-([0-9]+))?")
)

type locatedFinding struct {
	value       contracts.PanelFinding
	path        string
	first, last int64
}

func isOpenBlocker(finding contracts.PanelFinding) bool {
	return finding.Severity == findingBlocker &&
		(finding.Disposition == findingOpen || finding.Disposition == findingSentBack)
}

func parseFindings(data, actor string) ([]locatedFinding, bool) {
	var findings []locatedFinding
	var severity string
	var current *locatedFinding
	seen := make(map[string]bool)
	for line := range strings.SplitSeq(data, "\n") {
		line = strings.TrimSpace(line)
		if heading, ok := strings.CutPrefix(line, "# "); ok {
			severity = map[string]string{
				"Blockers":              findingBlocker,
				"Nits":                  "nit",
				"Deferred Or Follow-Up": "deferred",
			}[heading]
			current = nil
			continue
		}
		if severity == "" {
			continue
		}
		if current != nil && current.readDetail(strings.TrimPrefix(line, "- ")) {
			continue
		}
		if match := findingLine.FindStringSubmatch(line); match != nil {
			id := actor + "/" + match[1]
			if !seen[id] {
				if len(findings) == maxParts {
					return findings, true
				}
				seen[id] = true
				disposition := match[2]
				if disposition == "" {
					disposition = findingOpen
				}
				findings = append(findings, locatedFinding{value: contracts.PanelFinding{
					ID: id, ActorID: actor, Severity: severity, Disposition: disposition, Title: clip(match[3]),
				}})
				current = &findings[len(findings)-1]
				current.setLocation(line)
			} else {
				current = nil
			}
			continue
		}
	}
	return findings, false
}

func (f *locatedFinding) readDetail(line string) bool {
	key, value, ok := strings.Cut(line, ": ")
	if !ok {
		return false
	}
	switch strings.ToLower(key) {
	case "location":
		f.setLocation(value)
	case "evidence":
		f.value.Evidence = clip(value)
	case summaryKey:
		f.value.Summary = clip(value)
	case "requirement", "ref":
		f.value.Ref = clip(value)
	case "disposition":
		if slices.Contains([]string{findingOpen, findingSentBack, findingFixed, findingVerified}, value) {
			f.value.Disposition = value
		}
	case "repair":
		f.value.RepairStatus = clip(value)
	default:
		return false
	}
	return true
}

func (f *locatedFinding) setLocation(value string) {
	match := findingLocation.FindStringSubmatch(value)
	if match == nil {
		return
	}
	first, err := strconv.ParseInt(match[2], 10, 32)
	if err != nil || first < 1 {
		return
	}
	last := first
	if match[3] != "" {
		last, err = strconv.ParseInt(match[3], 10, 32)
		if err != nil || last < first {
			return
		}
	}
	f.value.Location, f.path, f.first, f.last = clip(match[0]), match[1], first, last
}

// Agreement groups only cross-reviewer findings joined by overlapping ranges.
func markAgreement(findings []locatedFinding) {
	parents := make([]int, len(findings))
	for i := range parents {
		parents[i] = i
	}
	root := func(i int) int {
		for parents[i] != i {
			i = parents[i]
		}
		return i
	}
	for i, a := range findings {
		for j, b := range findings[:i] {
			if a.path != "" && a.path == b.path && a.value.ActorID != b.value.ActorID &&
				a.first <= b.last && b.first <= a.last {
				ra, rb := root(i), root(j)
				parents[max(ra, rb)] = min(ra, rb)
			}
		}
	}
	for i := range findings {
		if r := root(i); r != i {
			key := findings[r].value.ID
			findings[i].value.OverlapKey = key
			findings[r].value.OverlapKey = key
		}
	}
}
