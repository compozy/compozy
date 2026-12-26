package speccycle

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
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
var overviewIDRange = regexp.MustCompile(
	`\b(US|UT|IT|E2E)-([0-9]+)\s*(?:[-–—]|[Tt][Oo])\s*(US|UT|IT|E2E)-([0-9]+)\b`,
)

var overviewWithdrawnStory = regexp.MustCompile(
	`(?i)\bUS-[0-9]+(?:\s*(?:[-–—]|to)\s*US-[0-9]+)?\b|\(withdrawn\)`,
)
var overviewWithdrawnTest = regexp.MustCompile(
	`(?i)\b(?:UT|IT|E2E)-[0-9]+(?:\s*(?:[-–—]|to)\s*(?:UT|IT|E2E)-[0-9]+)?\b|\(withdrawn\)`,
)

// overviewWithdrawnIDs associates each marker with the previous matching ID or range on its line.
func overviewWithdrawnIDs(content string, pattern *regexp.Regexp) map[string]bool {
	retired := make(map[string]bool)
	for line := range strings.SplitSeq(content, "\n") {
		previous := ""
		for _, token := range pattern.FindAllString(line, -1) {
			if !strings.EqualFold(token, "(withdrawn)") {
				previous = token
				continue
			}
			for id := range overviewIDs(strings.ToUpper(previous)) {
				retired[id] = true
			}
		}
	}
	return retired
}

func overviewActiveIDs(content string, retired map[string]bool) map[string]bool {
	ids := overviewIDs(content)
	for id := range retired {
		delete(ids, id)
	}
	return ids
}

func overviewIDs(text string) map[string]bool {
	ids := make(map[string]bool)
	for _, id := range overviewID.FindAllString(text, -1) {
		ids[id] = true
	}
	for _, match := range overviewIDRange.FindAllStringSubmatch(text, -1) {
		if len(match[2]) > 19 || len(match[4]) > 19 {
			continue
		}
		first, err1 := strconv.Atoi(match[2])
		last, err2 := strconv.Atoi(match[4])
		if err1 != nil || err2 != nil || match[1] != match[3] || last < first || last-first > 10000 {
			continue
		}
		for offset := 0; offset < last-first+1; offset++ {
			i := first + offset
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

// overviewADRNames lists the ADR files and reports whether all users can traverse their directory.
// It uses one directory handle that does not follow links, because a link can lead outside the workspace.
func overviewADRNames(ctx context.Context, dir string) (names []string, traversable bool, err error) {
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	directory, err := fileutil.OpenDirectory(filepath.Join(dir, "adrs"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer func() { err = errors.Join(err, directory.Close()) }()
	info, err := directory.Stat()
	if err != nil {
		return nil, false, err
	}
	entries, err := directory.ReadDir()
	if err != nil {
		return nil, false, err
	}
	for _, name := range entries {
		if strings.HasSuffix(name, ".md") {
			names = append(names, filepath.Join("adrs", name))
		}
	}
	slices.Sort(names)
	return names, info.Mode().Perm()&0o011 == 0o011, nil
}

func overviewDocuments(ctx context.Context, dir string) (map[string][]byte, os.FileMode, error) {
	mode := os.FileMode(0o644)
	if err := ctx.Err(); err != nil {
		return nil, mode, fmt.Errorf("read source documents: %w", err)
	}
	names := []string{"_spec.md", "_user_stories.md", "_tests.md", "_slices.md", "_dx.md", "_uiux.md"}
	adrs, traversable, err := overviewADRNames(ctx, dir)
	if err != nil {
		return nil, mode, fmt.Errorf("list ADR documents: %w", err)
	}
	if !traversable {
		mode = 0o600
	}
	names = append(names, adrs...)
	docs := make(map[string][]byte)
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return nil, mode, fmt.Errorf("read source %s: %w", name, err)
		}
		data, info, err := fileutil.ReadRegularFile(filepath.Join(dir, name))
		if err != nil {
			// A subdirectory of adrs can have a name that ends in .md.
			nested := errors.Is(err, fileutil.ErrDirectory) && slices.Contains(adrs, name)
			if nested || errors.Is(err, fs.ErrNotExist) ||
				(name == "_tests.md" && errors.Is(err, fs.ErrPermission)) {
				continue
			}
			return nil, mode, fmt.Errorf("read source %s: %w", name, err)
		}
		mode &= info.Mode().Perm()
		docs[filepath.ToSlash(name)] = data
	}
	return docs, mode, nil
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
			adr := readOverviewADR(name, content)
			if adr.ID != "" {
				all[adr.ID] = true
			}
			facts.ADRs = append(facts.ADRs, adr)
		}
	}
	stories := string(docs["_user_stories.md"])
	retiredStories := overviewWithdrawnIDs(stories, overviewWithdrawnStory)
	for id := range overviewActiveIDs(stories, retiredStories) {
		if strings.HasPrefix(id, "US-") {
			facts.Stories++
		}
	}
	tests := string(docs["_tests.md"])
	retiredTests := overviewWithdrawnIDs(tests, overviewWithdrawnTest)
	activeTests := overviewActiveIDs(tests, retiredTests)
	facts.Tests = overviewTestCount(activeTests)
	plan, ok := parsePlan(string(docs["_slices.md"]))
	facts.PlanOK = ok
	waves := planWaves(plan)
	linked := make(map[string]bool)
	for _, part := range plan {
		if !part.TestsKnown {
			facts.MissingTestSlices = append(facts.MissingTestSlices, part.ID)
		}
		ids := overviewActiveIDs(part.Tests, retiredTests)
		for id := range ids {
			linked[id] = true
		}
		facts.Slices = append(
			facts.Slices,
			overview.Slice{
				ID:         part.ID,
				Label:      part.Title,
				Layer:      part.Layer,
				DependsOn:  part.Dependencies,
				Wave:       waves[part.ID],
				Tests:      overviewTestCount(ids),
				TestsKnown: part.TestsKnown,
				TestsNote:  overviewTestsNote(part),
			},
		)
	}
	facts.UnlinkedIDs = unlinkedOverviewTests(activeTests, linked)
	facts.Unlinked = len(facts.UnlinkedIDs)
	if facts.TestsKnown && facts.PlanOK && facts.Unlinked == 0 {
		for i := range facts.Slices {
			if !plan[i].TestsUnknown {
				facts.Slices[i].TestsKnown = true
			}
		}
	}
	return facts, all
}

func unlinkedOverviewTests(activeTests, linked map[string]bool) []string {
	var unlinked []string
	for id := range activeTests {
		if !linked[id] &&
			(strings.HasPrefix(id, "UT-") || strings.HasPrefix(id, "IT-") || strings.HasPrefix(id, "E2E-")) {
			unlinked = append(unlinked, id)
		}
	}
	slices.Sort(unlinked)
	return unlinked
}

func overviewTestsNote(part partPlan) string {
	count := overviewTestCount(overviewIDs(part.Tests))
	if part.TestsUnknown && count.Unit+count.Integration+count.EndToEnd == 0 {
		return strings.TrimSpace(part.Tests)
	}
	return ""
}
