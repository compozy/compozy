package speccycle

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/compozy/compozy/extensions/spec-cycle/overview"
	"github.com/compozy/compozy/internal/fileutil"
)

var overviewID = regexp.MustCompile(`\b(?:US|UT|IT|E2E|ADR)-[0-9]+\b`)
var overviewIDRange = regexp.MustCompile(`\b(UT|IT|E2E)-([0-9]+)\s*(?:[-–—]|to)\s*(UT|IT|E2E)-([0-9]+)\b`)

func overviewIDs(text string) map[string]bool {
	ids := make(map[string]bool)
	for _, id := range overviewID.FindAllString(text, -1) {
		ids[id] = true
	}
	for _, match := range overviewIDRange.FindAllStringSubmatch(text, -1) {
		first, err1 := strconv.Atoi(match[2])
		last, err2 := strconv.Atoi(match[4])
		if err1 != nil || err2 != nil || match[1] != match[3] || last < first || last-first > 10000 {
			continue
		}
		for i := first; i <= last; i++ {
			ids[fmt.Sprintf("%s-%0*d", match[1], len(match[2]), i)] = true
		}
	}
	return ids
}

func overviewTestCount(ids map[string]bool) overview.TestCount {
	var count overview.TestCount
	for id := range ids {
		switch {
		case strings.HasPrefix(id, "UT-"):
			count.Unit++
		case strings.HasPrefix(id, "IT-"):
			count.Integration++
		case strings.HasPrefix(id, "E2E-"):
			count.EndToEnd++
		}
	}
	return count
}

func overviewDocuments(dir string) (map[string][]byte, error) {
	names := []string{"_spec.md", "_user_stories.md", "_tests.md", "_slices.md", "_dx.md", "_uiux.md"}
	adrs, err := filepath.Glob(filepath.Join(dir, "adrs", "*.md"))
	if err != nil {
		return nil, err
	}
	for _, path := range adrs {
		names = append(names, filepath.Join("adrs", filepath.Base(path)))
	}
	docs := make(map[string][]byte)
	for _, name := range names {
		_, path, err := fileutil.ResolveExistingPathWithinRoot(dir, filepath.Join(dir, name))
		if err != nil {
			if _, statErr := os.Lstat(filepath.Join(dir, name)); os.IsNotExist(statErr) {
				continue
			}
			return nil, fmt.Errorf("read source %s: %w", name, err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			if name == "_tests.md" {
				continue
			}
			return nil, fmt.Errorf("read source %s: %w", name, err)
		}
		docs[filepath.ToSlash(name)] = data
	}
	return docs, nil
}

func collectOverviewFacts(dir string, docs map[string][]byte) (overview.Facts, map[string]bool) {
	facts := overview.Facts{Slug: filepath.Base(dir)}
	_, facts.TestsKnown = docs["_tests.md"]
	all := make(map[string]bool)
	var names []string
	for name := range docs {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		content := string(docs[name])
		ids := overviewIDs(content)
		for id := range ids {
			all[id] = true
		}
		facts.Files = append(facts.Files, overview.File{Name: name, Href: name, Words: len(strings.Fields(content))})
		if strings.HasPrefix(name, "adrs/") {
			adr := overview.ADR{Href: name}
			for _, line := range strings.Split(content, "\n") {
				if adr.Title == "" && strings.HasPrefix(line, "# ") {
					adr.Title = strings.TrimSpace(strings.TrimPrefix(line, "# "))
				}
				if strings.Contains(strings.ToLower(line), "status:") {
					_, adr.Status, _ = strings.Cut(line, ":")
					adr.Status = strings.Trim(strings.TrimSpace(adr.Status), "*")
				}
			}
			adr.ID = overviewID.FindString(name)
			if adr.ID == "" {
				adr.ID = overviewID.FindString(adr.Title)
			}
			if adr.ID != "" {
				all[adr.ID] = true
			}
			facts.ADRs = append(facts.ADRs, adr)
		}
	}
	for id := range overviewIDs(string(docs["_user_stories.md"])) {
		if strings.HasPrefix(id, "US-") {
			facts.Stories++
		}
	}
	facts.Tests = overviewTestCount(overviewIDs(string(docs["_tests.md"])))
	plan, ok := parsePlan(string(docs["_slices.md"]))
	facts.PlanOK = ok
	waves := planWaves(plan)
	linked := make(map[string]bool)
	for _, part := range plan {
		ids := overviewIDs(part.Tests)
		for id := range ids {
			linked[id] = true
		}
		facts.Slices = append(facts.Slices, overview.Slice{ID: part.ID, Label: part.Title, Layer: part.Layer, DependsOn: part.Dependencies, Wave: waves[part.ID], Tests: overviewTestCount(ids), TestsKnown: part.TestsKnown})
	}
	for id := range overviewIDs(string(docs["_tests.md"])) {
		if !linked[id] && (strings.HasPrefix(id, "UT-") || strings.HasPrefix(id, "IT-") || strings.HasPrefix(id, "E2E-")) {
			facts.Unlinked++
		}
	}
	if facts.TestsKnown && facts.PlanOK && facts.Unlinked == 0 {
		for i := range facts.Slices {
			facts.Slices[i].TestsKnown = true
		}
	}
	return facts, all
}
