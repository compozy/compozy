package speccycle

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/compozy/compozy/extensions/spec-cycle/overview"
)

func TestOverviewValidation(t *testing.T) {
	t.Parallel()
	t.Run("Should preserve inline text in source anchors and ADR facts", func(t *testing.T) {
		t.Parallel()
		content := "# ADR-001: **Use** `cache`\n\n## Status\n\nAccepted\n"
		adr := readOverviewADR("adrs/ADR-001.md", content)
		if adr.Title != "Use cache" || adr.Status != "Accepted" {
			t.Fatalf("ADR = %+v", adr)
		}
		docs := map[string][]byte{"_spec.md": []byte("# **Use** `cache`\n")}
		if problem := overviewSourceProblem("_spec.md#use-cache", docs); problem != "" {
			t.Fatal(problem)
		}
	})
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
			validation, ok := errors.AsType[*OverviewValidationError](err)
			if !ok || len(validation.Problems) != 1 {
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
		for i := range 25 {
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
	t.Run("Should reject empty headings misplaced prose and ADRs without files", func(t *testing.T) {
		t.Parallel()
		dir := overviewFixture(t)
		docs, err := overviewDocuments(dir)
		if err != nil {
			t.Fatal(err)
		}
		docs["_spec.md"] = append(docs["_spec.md"], []byte("\nADR-999\n")...)
		facts, ids := collectOverviewFacts(dir, docs)
		summary, err := os.ReadFile(filepath.Join(dir, "_overview.md"))
		if err != nil {
			t.Fatal(err)
		}
		for _, tc := range []struct{ extra, message string }{{"\n#\n", "Add text to this heading"}, {"\n# Later\nMisplaced prose.\n", "Move this text into a section"}, {"\n```spec:decisions\n- {adr: ADR-999, title: Missing}\n```\n", "Unknown decisions.adr: ADR-999"}} {
			_, err := parseOverview(append(append([]byte{}, summary...), []byte(tc.extra)...), docs, facts, ids)
			if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("error = %v", err)
			}
		}
		if _, err := parseOverview(
			[]byte(strings.ReplaceAll(string(summary), "\n", "\r\n")),
			docs,
			facts,
			ids,
		); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Should report each reference at its own component line", func(t *testing.T) {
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
		data := string(
			summary,
		) + "\nProse section: missing\n\n```spec:confirm\n- {section: missing, title: One}\n```\n\n```spec:confirm\n- {section: missing, title: Two}\n```\n"
		_, err = parseOverview([]byte(data), docs, facts, ids)
		validation, ok := errors.AsType[*OverviewValidationError](err)
		if !ok || len(validation.Problems) != 2 {
			t.Fatalf("error = %v", err)
		}
		beforeFirst, _, foundFirst := strings.Cut(data, "- {section: missing")
		beforeSecond, _, foundSecond := strings.CutLast(data, "- {section: missing")
		if !foundFirst || !foundSecond {
			t.Fatal("missing confirmation entries")
		}
		first := strings.Count(beforeFirst, "\n") + 1
		second := strings.Count(beforeSecond, "\n") + 1
		if validation.Problems[0].Line != first || validation.Problems[1].Line != second {
			t.Fatalf("positions = %+v", validation.Problems)
		}
	})
}
