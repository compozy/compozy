package speccycle

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/compozy/compozy/extensions/spec-cycle/overview"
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

// This suite owns validation, source facts, and atomic publication of the approval page.
func TestOverviewGeneration(t *testing.T) {
	t.Parallel()
	t.Run("Should report one absolute YAML line without internal Go types", func(t *testing.T) {
		t.Parallel()
		problems := &OverviewValidationError{}
		var value struct {
			Title string `yaml:"title"`
		}
		decodeOverviewYAML("title: Good\nCLI: wrong\n", &value, 10, "spec:facts", problems)
		if len(problems.Problems) != 1 || problems.Problems[0].Line != 11 ||
			strings.Contains(problems.Error(), "type ") || strings.Count(problems.Error(), "line ") != 1 ||
			!strings.Contains(problems.Error(), `Unknown key "CLI" in spec:facts`) {
			t.Fatalf("problems = %v", problems)
		}
	})
	t.Run("Should retain an empty delivery component for the derived roadmap", func(t *testing.T) {
		t.Parallel()
		dir := overviewFixture(t)
		docs, err := overviewDocuments(dir)
		if err != nil {
			t.Fatal(err)
		}
		facts, ids := collectOverviewFacts(dir, docs)
		summary, err := os.ReadFile(filepath.Join(dir, "_overview.md"))
		if err != nil {
			t.Fatal(err)
		}
		summary = append(summary, []byte("\n```spec:delivery\n[]\n```\n")...)
		page, err := parseOverview(summary, docs, facts, ids)
		if err != nil {
			t.Fatal(err)
		}
		sections := page.Groups[0].Sections
		blocks := sections[len(sections)-1].Blocks
		if blocks[len(blocks)-1].Delivery == nil {
			t.Fatal("delivery component was lost")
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
		var validation *OverviewValidationError
		if !errors.As(err, &validation) || len(validation.Problems) < 8 {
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
		docs, err := overviewDocuments(dir)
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
	t.Run("Should create a readable project document and preserve an existing mode", func(t *testing.T) {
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
		if info.Mode().Perm() != 0o644 {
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
		if info.Mode().Perm() != 0o640 {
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
	t.Run("Should accept turn rows and labeled limits with numeric positions", func(t *testing.T) {
		t.Parallel()
		problems := &OverviewValidationError{}
		var change overview.Change
		decodeOverviewYAML(
			"before: {items: [{turn: true, text: Prompt, detail: Reply}]}\n",
			&change,
			1,
			"spec:change",
			problems,
		)
		limitsYAML := "- {label: Size, value: 2048, min: 64, max: 65536, value_label: 2 MB, min_label: 64 KB, max_label: 64 MB}\n"
		var limits []overview.Limit
		decodeOverviewYAML(limitsYAML, &limits, 1, "spec:limits", problems)
		validateOverviewValues(limitsYAML, 1, problems)
		if len(problems.Problems) != 0 || !change.Before.Items[0].Turn || limits[0].ValueLabel != "2 MB" {
			t.Fatalf("result = %+v, %+v, %v", change, limits, problems)
		}
	})
	t.Run("Should reject limit labels without numbers and nonboolean turns together", func(t *testing.T) {
		t.Parallel()
		problems := &OverviewValidationError{}
		validateOverviewValues("min_label: Small\nmax_label: Large\nvalue_label: Current\nturn: yes\n", 10, problems)
		if len(problems.Problems) != 4 {
			t.Fatalf("problems = %v", problems)
		}
		for _, problem := range problems.Problems {
			if problem.Line < 10 || problem.Line > 13 {
				t.Fatalf("line = %d", problem.Line)
			}
		}
	})
	t.Run("Should preserve complete prose Markdown around structural nodes", func(t *testing.T) {
		t.Parallel()
		dir := overviewFixture(t)
		path := filepath.Join(dir, "_overview.md")
		summary, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		summary = []byte(strings.Replace(string(summary), "# Understand", "Understand\n==========", 1))
		prose := "\n```go\nfunc edgeCase() {}\n```\n\n---\n\n<div>\nAuthored text\n</div>\n"
		if err := os.WriteFile(path, append(summary, []byte(prose)...), 0o600); err != nil {
			t.Fatal(err)
		}
		docs, err := overviewDocuments(dir)
		if err != nil {
			t.Fatal(err)
		}
		facts, ids := collectOverviewFacts(dir, docs)
		page, err := parseOverview(append(summary, []byte(prose)...), docs, facts, ids)
		if err != nil {
			t.Fatal(err)
		}
		sections := page.Groups[0].Sections
		blocks := sections[len(sections)-1].Blocks
		if page.Groups[0].Title != "Understand" || !strings.Contains(blocks[len(blocks)-1].Prose, prose) {
			t.Fatalf("page lost source: %+v", page)
		}
		result, err := RenderOverview(context.Background(), dir, dir, false)
		if err != nil {
			t.Fatal(err)
		}
		output, err := os.ReadFile(result.Path)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(output), "<pre><code") || !strings.Contains(string(output), "edgeCase") {
			t.Fatal("fenced source did not render as code")
		}
	})
	t.Run("Should reject reference definitions instead of silently losing their scope", func(t *testing.T) {
		t.Parallel()
		dir := overviewFixture(t)
		docs, err := overviewDocuments(dir)
		if err != nil {
			t.Fatal(err)
		}
		facts, ids := collectOverviewFacts(dir, docs)
		summary, err := os.ReadFile(filepath.Join(dir, "_overview.md"))
		if err != nil {
			t.Fatal(err)
		}
		_, err = parseOverview(append(summary, []byte("\n[guide]: _spec.md\n\nRead [guide].\n")...), docs, facts, ids)
		if err == nil || !strings.Contains(err.Error(), "Use inline links") {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("Should locate empty components and report one YAML syntax error", func(t *testing.T) {
		t.Parallel()
		dir := overviewFixture(t)
		docs, err := overviewDocuments(dir)
		if err != nil {
			t.Fatal(err)
		}
		facts, ids := collectOverviewFacts(dir, docs)
		summary, err := os.ReadFile(filepath.Join(dir, "_overview.md"))
		if err != nil {
			t.Fatal(err)
		}
		prefix := string(summary) + strings.Repeat("\n", 30)
		fenceLine := strings.Count(prefix, "\n") + 1
		for _, tc := range []struct {
			kind, body, message string
			line                int
		}{
			{"delivery", "", "Add a value to spec:delivery", fenceLine},
			{"callout", "title: [broken\n", "yaml:", 0},
		} {
			_, err := parseOverview([]byte(prefix+"```spec:"+tc.kind+"\n"+tc.body+"```\n"), docs, facts, ids)
			var validation *OverviewValidationError
			if !errors.As(err, &validation) || len(validation.Problems) != 1 {
				t.Fatalf("error = %v", err)
			}
			if tc.line > 0 && validation.Problems[0].Line != tc.line {
				t.Fatalf("line = %d, want %d", validation.Problems[0].Line, tc.line)
			}
			if !strings.Contains(err.Error(), tc.message) || strings.Contains(err.Error(), "one YAML document") {
				t.Fatalf("error = %v", err)
			}
		}
	})
	t.Run("Should resolve Unicode anchors and suggest valid duplicate anchors", func(t *testing.T) {
		t.Parallel()
		docs := map[string][]byte{"_spec.md": []byte("## Regras de negócio\n## Regras de negócio\n## API_v2 - 日本語!\n")}
		for _, anchor := range []string{"regras-de-negócio", "regras-de-negócio-1", "api_v2---日本語"} {
			if problem := overviewSourceProblem("_spec.md#"+anchor, docs); problem != "" {
				t.Fatal(problem)
			}
		}
		if problem := overviewSourceProblem(
			"_spec.md#wrong",
			docs,
		); !strings.Contains(
			problem,
			"#regras-de-negócio-1",
		) {
			t.Fatalf("problem = %s", problem)
		}
		var headings string
		for i := 0; i < 25; i++ {
			headings += fmt.Sprintf("## Heading %d\n", i)
		}
		docs["many.md"] = []byte(headings)
		if problem := overviewSourceProblem(
			"many.md#heading-24x",
			docs,
		); !strings.Contains(problem, "Nearest valid anchors") ||
			!strings.Contains(problem, "#heading-24") {
			t.Fatalf("problem = %s", problem)
		}
	})
	t.Run("Should require bounded limit values and at most eight tabs", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct{ kind, body, message string }{
			{"limits", "- {label: Missing, text: Unknown}", "Set value for each limit"},
			{"limits", "- {value: 11, min: 1, max: 10}", "Keep value between min and max"},
			{"limits", "- {value: 0, min: 1, max: 10}", "Keep value between min and max"},
			{"tabs", strings.Repeat("- {label: Tab, code: sample}\n", 9), "Use at most 8 tabs"},
		} {
			problems := &OverviewValidationError{}
			validateOverviewComponent(tc.kind, tc.body, 20, problems)
			if len(problems.Problems) != 1 || !strings.Contains(problems.Error(), tc.message) ||
				problems.Problems[0].Line < 20 {
				t.Fatalf("problems = %v", problems)
			}
		}
		problems := &OverviewValidationError{}
		validateOverviewComponent(
			"limits",
			"- {value: 0, min: 0, max: 10}\n- {value: 10, min: 0, max: 10}",
			1,
			problems,
		)
		validateOverviewComponent("tabs", strings.Repeat("- {label: Tab}\n", 8), 1, problems)
		if len(problems.Problems) > 0 {
			t.Fatal(problems)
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
