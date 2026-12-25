package speccycle

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/internal/fileutil"
)

func overviewFixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"_spec.md":         "# Overview\nUS-001\n",
		"_user_stories.md": "# Stories\nUS-001\n",
		"_tests.md":        "# Tests\nUT-001–UT-014\nIT-001\nE2E-001\n",
		"_slices.md":       twoPartPlan + "\n| Slice | Tests |\n| --- | --- |\n| S1 | UT-001–UT-014 |\n",
		"adrs/ADR-001.md":  "# ADR-001: Keep files\nStatus: Accepted\n",
	}
	summary := "---\ntitle: Review\nsummary: Check this change.\nlang: en\n---\n# Understand\n"
	for _, id := range []string{"problem", "change", "scope", "delivery", "confirm"} {
		summary += "\n## " + id + " {#" + id + " source=\"_spec.md#overview\"}\n\nRead the source.\n"
	}
	files["_overview.md"] = summary
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// openOverviewSources adds the optional documents and lets all users read every source.
func openOverviewSources(t *testing.T, dir string) {
	t.Helper()
	for _, optional := range []string{"_dx.md", "_uiux.md"} {
		if err := os.WriteFile(filepath.Join(dir, optional), []byte("# Details"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	docs, _, err := overviewDocuments(t.Context(), dir)
	if err != nil {
		t.Fatal(err)
	}
	docs["_overview.md"] = nil
	for name := range docs {
		if err := os.Chmod(filepath.Join(dir, name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Join(dir, "adrs"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// This suite owns validation, source facts, and atomic publication of the approval page.
func TestOverviewGeneration(t *testing.T) {
	t.Parallel()
	t.Run("Should name incomplete slices and unassigned test IDs before approval", func(t *testing.T) {
		t.Parallel()
		dir := overviewFixture(t)
		result, err := RenderOverview(t.Context(), dir, dir, false)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(result.Warnings, "List test IDs or none for slices S2") ||
			!slices.Contains(result.Warnings, "Assign these tests to slices: E2E-001, IT-001") {
			t.Fatalf("warnings = %v", result.Warnings)
		}
	})
	t.Run("Should cancel while another publication holds the lock", func(t *testing.T) {
		overviewPublication <- struct{}{}
		defer func() { <-overviewPublication }()
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := RenderOverview(ctx, t.TempDir(), "", false); !errors.Is(err, context.Canceled) {
			t.Fatalf("publication error = %v", err)
		}
	})
	t.Run("Should publish complete pages during concurrent calls", func(t *testing.T) {
		t.Parallel()
		dir := overviewFixture(t)
		results := make(chan error, 4)
		for range 4 {
			go func() {
				_, err := RenderOverview(t.Context(), dir, dir, false)
				results <- err
			}()
		}
		for range 4 {
			if err := <-results; err != nil {
				t.Error(err)
			}
		}
		data, err := os.ReadFile(filepath.Join(dir, "_overview.html"))
		if err != nil || !strings.Contains(string(data), "</html>") {
			t.Fatalf("publication error = %v", err)
		}
	})
	t.Run("Should open the page only to readers of every source", func(t *testing.T) {
		t.Parallel()
		for _, restricted := range []string{
			"_overview.md", "_spec.md", "_user_stories.md", "_tests.md", "_slices.md", "_dx.md", "_uiux.md",
			"adrs/ADR-001.md", "adrs",
		} {
			t.Run("Should restrict publication using "+restricted, func(t *testing.T) {
				openMode, closedMode := os.FileMode(0o644), os.FileMode(0o640)
				if restricted == "adrs" {
					openMode, closedMode = 0o755, 0o750
				}
				for _, tc := range []struct {
					name                  string
					prior, source, expect os.FileMode
				}{
					{name: "Should open a first page", source: openMode, expect: 0o644},
					{name: "Should restrict a first page", source: closedMode, expect: 0o600},
					{name: "Should restrict the replacement", prior: 0o644, source: closedMode, expect: 0o600},
					{name: "Should keep a page restriction", prior: 0o600, source: openMode, expect: 0o600},
				} {
					t.Run(tc.name, func(t *testing.T) {
						dir := overviewFixture(t)
						openOverviewSources(t, dir)
						page := filepath.Join(dir, "_overview.html")
						if tc.prior != 0 {
							if _, err := RenderOverview(t.Context(), dir, dir, false); err != nil {
								t.Fatal(err)
							}
							if err := os.Chmod(page, tc.prior); err != nil {
								t.Fatal(err)
							}
						}
						if err := os.Chmod(filepath.Join(dir, restricted), tc.source); err != nil {
							t.Fatal(err)
						}
						if _, err := RenderOverview(t.Context(), dir, dir, false); err != nil {
							t.Fatal(err)
						}
						info, err := os.Stat(page)
						if err != nil {
							t.Fatal(err)
						}
						if runtime.GOOS != "windows" && info.Mode().Perm() != tc.expect {
							t.Fatalf("mode = %o, want %o", info.Mode().Perm(), tc.expect)
						}
					})
				}
			})
		}
	})
	t.Run("Should exclude withdrawn cases but retain reference IDs", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			name, stories, tests, slice                                    string
			storiesCount, unit, integration, endToEnd, unlinked, sliceUnit int
			retired                                                        []string
		}{
			{
				name:    "Should handle nearest matching kind",
				stories: "US-001 (WITHDRAWN)\nUS-002\n",
				tests:   "| US-001 | UT-001, UT-003 (withdrawn) |\nUT-002\n",
				slice:   "UT-001, UT-003", storiesCount: 1, unit: 2, unlinked: 1, sliceUnit: 1,
				retired: []string{"US-001", "UT-003"},
			},
			{
				name:    "Should handle heading with another kind",
				stories: "US-001\nUS-002\n",
				tests:   "UT-001\n### UT-003: Title for US-002 (WiThDrAwN)\n",
				slice:   "UT-001, UT-003", storiesCount: 2, unit: 1, sliceUnit: 1,
				retired: []string{"UT-003"},
			},
			{
				name:    "Should handle full ranges and all test layers",
				stories: "US-001–US-003 (withdrawn)\nUS-004\n",
				tests: "UT-001–UT-003 (withdrawn)\nIT-001 to IT-003 (withdrawn)\n" +
					"E2E-001—E2E-003 (withdrawn)\nUT-004\nIT-004\nE2E-004\n",
				slice: "UT-001–UT-004, IT-001-IT-003, E2E-001—E2E-003", storiesCount: 1, unit: 1, integration: 1,
				endToEnd: 1, unlinked: 2, sliceUnit: 1,
				retired: []string{"US-002", "UT-002", "IT-002", "E2E-002"},
			},
			{
				name:    "Should handle source authority and line boundary",
				stories: "US-001\n(withdrawn)\n",
				tests:   "UT-001\n(withdrawn)\nUS-001 (withdrawn)\n",
				slice:   "UT-001 (withdrawn)", storiesCount: 1, unit: 1, sliceUnit: 1,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				docs := map[string][]byte{
					"_user_stories.md": []byte(tc.stories),
					"_tests.md":        []byte(tc.tests),
					"_slices.md":       []byte(twoPartPlan + "\n| Slice | Tests |\n| S1 | " + tc.slice + " |\n"),
				}
				facts, all := collectOverviewFacts("spec", docs)
				if facts.Stories != tc.storiesCount || facts.Tests.Unit != tc.unit ||
					facts.Tests.Integration != tc.integration || facts.Tests.EndToEnd != tc.endToEnd ||
					facts.Unlinked != tc.unlinked || facts.Slices[0].Tests.Unit != tc.sliceUnit ||
					facts.Slices[0].Tests.Integration != 0 || facts.Slices[0].Tests.EndToEnd != 0 {
					t.Fatalf("facts = %+v", facts)
				}
				for _, id := range tc.retired {
					if !all[id] {
						t.Fatalf("withdrawn reference %s was lost", id)
					}
				}
			})
		}
	})
	t.Run("Should retain empty delivery and decisions components", func(t *testing.T) {
		t.Parallel()
		dir := overviewFixture(t)
		docs, _, err := overviewDocuments(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		facts, ids := collectOverviewFacts(dir, docs)
		summary, err := os.ReadFile(filepath.Join(dir, "_overview.md"))
		if err != nil {
			t.Fatal(err)
		}
		for _, literal := range []string{"[]", "null", "~"} {
			t.Run("Should retain decisions authored as "+literal, func(t *testing.T) {
				authored := string(summary) + "\n```spec:delivery\n[]\n```\n\n```spec:decisions\n" + literal + "\n```\n"
				page, err := parseOverview([]byte(authored), docs, facts, ids)
				if err != nil {
					t.Fatal(err)
				}
				sections := page.Groups[0].Sections
				blocks := sections[len(sections)-1].Blocks
				if blocks[len(blocks)-2].Delivery == nil {
					t.Fatal("delivery component was lost")
				}
				if blocks[len(blocks)-1].Decisions == nil {
					t.Fatal("decisions component was lost")
				}
			})
		}
	})
	t.Run("Should report all problems and preserve the existing page", func(t *testing.T) {
		t.Parallel()
		dir := overviewFixture(t)
		path := filepath.Join(dir, "_overview.html")
		if err := os.WriteFile(path, []byte("existing page"), 0o600); err != nil {
			t.Fatal(err)
		}
		invalid := "---\ntitle: Broken\n---\n# Group\n## Bad {#problem source=\"../outside.md\"}\n```spec:callout\ntone: wrong\nunknown: true\n```\nUS-999\n"
		if err := os.WriteFile(filepath.Join(dir, "_overview.md"), []byte(invalid), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := RenderOverview(context.Background(), dir, dir, false)
		validation, ok := errors.AsType[*OverviewValidationError](err)
		if !ok || len(validation.Problems) < 8 {
			t.Fatalf("validation = %v", err)
		}
		for _, problem := range validation.Problems {
			if problem.Line < 1 {
				t.Fatalf("problem lacks line: %+v", problem)
			}
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil || string(data) != "existing page" {
			t.Fatalf("page = %q, error = %v", data, readErr)
		}
	})
	t.Run("Should derive facts and preserve unexplained slices and decisions", func(t *testing.T) {
		t.Parallel()
		dir := overviewFixture(t)
		docs, _, err := overviewDocuments(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		facts, ids := collectOverviewFacts(dir, docs)
		if !facts.TestsKnown || facts.Stories != 1 || facts.Tests.Unit != 14 || facts.Tests.Integration != 1 ||
			facts.Tests.EndToEnd != 1 ||
			!facts.PlanOK ||
			len(facts.Slices) != 2 ||
			facts.Slices[1].Wave != 2 ||
			facts.Slices[1].TestsKnown ||
			len(facts.ADRs) != 1 ||
			facts.ADRs[0].Status != "Accepted" ||
			!ids["UT-007"] {
			t.Fatalf("facts = %+v", facts)
		}
	})
	t.Run("Should distinguish missing tests from an empty test plan", func(t *testing.T) {
		t.Parallel()
		facts, _ := collectOverviewFacts("spec", map[string][]byte{})
		if facts.TestsKnown {
			t.Fatal("missing tests reported as known")
		}
		facts, _ = collectOverviewFacts("spec", map[string][]byte{"_tests.md": []byte("# Tests\n")})
		if !facts.TestsKnown || facts.Tests.Unit != 0 {
			t.Fatalf("facts = %+v", facts)
		}
	})
	t.Run("Should infer zero tests only when all tests have a slice", func(t *testing.T) {
		t.Parallel()
		docs := map[string][]byte{
			"_tests.md":  []byte("UT-001"),
			"_slices.md": []byte(twoPartPlan + "\n| Slice | Tests |\n| S1 | UT-001 |\n"),
		}
		facts, _ := collectOverviewFacts("spec", docs)
		if !facts.Slices[1].TestsKnown || facts.Slices[1].Tests.Unit != 0 {
			t.Fatalf("facts = %+v", facts)
		}
		docs["_tests.md"] = []byte("UT-001 UT-002")
		facts, _ = collectOverviewFacts("spec", docs)
		if facts.Slices[1].TestsKnown {
			t.Fatal("unmapped tests cannot establish zero tests")
		}
	})
	t.Run("Should restrict a new page to its sources and preserve an existing mode", func(t *testing.T) {
		t.Parallel()
		dir := overviewFixture(t)
		result, err := RenderOverview(context.Background(), dir, dir, false)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(result.Path)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %o", info.Mode().Perm())
		}
		if err := os.Chmod(result.Path, 0o640); err != nil {
			t.Fatal(err)
		}
		if _, err := RenderOverview(context.Background(), dir, dir, false); err != nil {
			t.Fatal(err)
		}
		info, err = os.Stat(result.Path)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Fatalf("mode = %o", info.Mode().Perm())
		}
	})
	t.Run("Should read ADR status sections and omit the repeated ID from titles", func(t *testing.T) {
		t.Parallel()
		adr := readOverviewADR(
			"adrs/adr-002-choice.md",
			"# ADR-002: Keep the files\n\n## Status\n\nAccepted\n\n## Context\n\nA decision.\n",
		)
		if adr.ID != "ADR-002" || adr.Title != "Keep the files" || adr.Status != "Accepted" {
			t.Fatalf("ADR = %+v", adr)
		}
	})
	t.Run("Should require review before replacing an invalid stamp", func(t *testing.T) {
		t.Parallel()
		dir := overviewFixture(t)
		path := filepath.Join(dir, "_overview.html")
		if err := os.WriteFile(path, []byte("corrupt prior page"), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := RenderOverview(context.Background(), dir, dir, false)
		if err == nil || !strings.Contains(err.Error(), "summary_reviewed: true") {
			t.Fatalf("error = %v", err)
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != "corrupt prior page" {
			t.Fatalf("page = %q, error = %v", data, err)
		}
		if _, err := RenderOverview(context.Background(), dir, dir, true); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should refuse special outputs and source symlinks", func(t *testing.T) {
		t.Parallel()
		dir := overviewFixture(t)
		target := filepath.Join(dir, "source.md")
		if err := os.WriteFile(target, []byte("# Overview"), 0o600); err != nil {
			t.Fatal(err)
		}
		source := filepath.Join(dir, "_spec.md")
		if err := os.Remove(source); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, source); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		if _, err := RenderOverview(context.Background(), dir, dir, false); !errors.Is(err, fileutil.ErrSymlink) {
			t.Fatalf("source symlink error = %v", err)
		}
		linkedDir := overviewFixture(t)
		if err := os.RemoveAll(filepath.Join(linkedDir, "adrs")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(dir, "adrs"), filepath.Join(linkedDir, "adrs")); err != nil {
			t.Fatal(err)
		}
		_, err := RenderOverview(t.Context(), linkedDir, linkedDir, false)
		if !errors.Is(err, fileutil.ErrSymlink) || strings.Contains(err.Error(), "ADR-001") {
			t.Fatalf("ADR directory symlink error = %v", err)
		}
		fifoDir := overviewFixture(t)
		mkfifo, err := exec.LookPath("mkfifo")
		if err != nil {
			t.Skip("mkfifo unavailable")
		}
		if output, err := exec.CommandContext(t.Context(), mkfifo, filepath.Join(fifoDir, "_overview.html")).
			CombinedOutput(); err != nil {
			t.Fatalf("mkfifo: %s: %v", output, err)
		}
		if _, err := RenderOverview(
			context.Background(),
			fifoDir,
			fifoDir,
			false,
		); !errors.Is(
			err,
			fileutil.ErrNotRegular,
		) {
			t.Fatalf("FIFO output error = %v", err)
		}
	})
	t.Run("Should not infer zero for an explicitly unknown test cell", func(t *testing.T) {
		t.Parallel()
		docs := map[string][]byte{
			"_tests.md":  []byte("UT-001"),
			"_slices.md": []byte(twoPartPlan + "\n| Slice | Tests |\n| S1 | UT-001 |\n| S2 | TBD |\n"),
		}
		facts, _ := collectOverviewFacts("spec", docs)
		if facts.Unlinked != 0 || facts.Slices[1].TestsKnown {
			t.Fatalf("facts = %+v", facts)
		}
	})
	t.Run("Should render for the first time with missing optional documents", func(t *testing.T) {
		t.Parallel()
		for _, missingTests := range []bool{false, true} {
			dir := overviewFixture(t)
			if missingTests {
				if err := os.Remove(filepath.Join(dir, "_tests.md")); err != nil {
					t.Fatal(err)
				}
			}
			result, err := RenderOverview(context.Background(), dir, dir, false)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(result.Path); err != nil {
				t.Fatal(err)
			}
			if missingTests && !slices.Contains(result.Warnings, "The test document is missing or unreadable") {
				t.Fatalf("warnings = %v", result.Warnings)
			}
		}
	})
	t.Run("Should preserve unknown test cell notes without inventing a count", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			cell, note string
			known      bool
		}{{"Integrated QA walk (`RT-conversation-rewind`)", "Integrated QA walk (`RT-conversation-rewind`)", false}, {"TBD", "TBD", false}, {"none", "", true}, {"UT-001", "", true}} {
			docs := map[string][]byte{
				"_tests.md":  []byte("UT-001"),
				"_slices.md": []byte(twoPartPlan + "\n| Slice | Tests |\n| S1 | " + tc.cell + " |\n"),
			}
			facts, _ := collectOverviewFacts("spec", docs)
			if facts.Slices[0].TestsNote != tc.note || facts.Slices[0].TestsKnown != tc.known {
				t.Fatalf("cell %q: %+v", tc.cell, facts.Slices[0])
			}
		}
	})
	t.Run("Should retain the baseline until the summary changes or review accepts it", func(t *testing.T) {
		t.Parallel()
		dir := overviewFixture(t)
		ctx := context.Background()
		if _, err := RenderOverview(ctx, dir, dir, false); err != nil {
			t.Fatal(err)
		}
		source := filepath.Join(dir, "_spec.md")
		if err := os.WriteFile(source, []byte("# Overview\nChanged.\nUS-001\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		for range 2 {
			result, err := RenderOverview(ctx, dir, dir, false)
			if err != nil || !slices.Equal(result.Stale, []string{"_spec.md"}) {
				t.Fatalf("result = %+v, error = %v", result, err)
			}
		}
		result, err := RenderOverview(ctx, dir, dir, true)
		if err != nil || len(result.Stale) != 0 {
			t.Fatalf("review = %+v, error = %v", result, err)
		}
		if err := os.WriteFile(filepath.Join(dir, "_run.md"), []byte("runtime changes"), 0o600); err != nil {
			t.Fatal(err)
		}
		result, err = RenderOverview(ctx, dir, dir, false)
		if err != nil || len(result.Stale) != 0 {
			t.Fatalf("runtime = %+v, error = %v", result, err)
		}
		summaryPath := filepath.Join(dir, "_overview.md")
		summary, err := os.ReadFile(summaryPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(source, []byte("# Overview\nChanged again.\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(
			summaryPath,
			[]byte(strings.ReplaceAll(string(summary), "Check this change.", "Review this change.")),
			0o600,
		); err != nil {
			t.Fatal(err)
		}
		result, err = RenderOverview(ctx, dir, dir, false)
		if err != nil || len(result.Stale) != 0 {
			t.Fatalf("summary = %+v, error = %v", result, err)
		}
	})
}
