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

func TestOverviewValidation(t *testing.T) {
	t.Parallel()
	t.Run("Should validate aliased limits lanes and events as their targets", func(t *testing.T) {
		t.Parallel()
		const (
			outside = "Keep value between min and max"
			mapping = "Use a mapping for each limit"
			missing = "Set at for each timeline event"
			lane    = "Use a mapping for each timeline lane"
			merged  = "Write each field. Merge keys are not supported"
		)
		for _, tc := range []struct {
			name, kind, body string
			want             []OverviewProblem
		}{
			{name: "Should accept a repeated limit", kind: "limits", body: "- &limit {value: 5, min: 0, max: 10}\n- *limit"},
			{
				name: "Should reject a repeated limit out of range", kind: "limits",
				body: "- &limit {value: 11, min: 0, max: 10}\n- *limit", want: []OverviewProblem{{1, outside}, {1, outside}},
			},
			{
				name: "Should reject a null limit", kind: "limits", body: "- &limit null\n- *limit",
				want: []OverviewProblem{{1, mapping}, {1, mapping}},
			},
			{
				name: "Should reject a scalar limit", kind: "limits", body: "- &limit scalar\n- *limit",
				want: []OverviewProblem{{1, mapping}, {1, mapping}},
			},
			{
				name: "Should accept a repeated lane and events", kind: "timeline",
				body: "- &lane {events: &events [{at: 1}]}\n- *lane\n- {events: *events}",
			},
			{name: "Should accept a repeated event", kind: "timeline", body: "- events: [&event {at: 1}, *event]"},
			{
				name: "Should reject an event without at", kind: "timeline",
				body: "- events: [&event {text: Missing}, *event]", want: []OverviewProblem{{1, missing}, {1, missing}},
			},
			{
				name: "Should reject a null lane", kind: "timeline", body: "- &lane null\n- *lane",
				want: []OverviewProblem{{1, lane}, {1, lane}},
			},
			{
				name: "Should reject a scalar event", kind: "timeline", body: "- events: [&event scalar, *event]",
				want: []OverviewProblem{{1, missing}, {1, missing}},
			},
			{
				name: "Should reject a merged limit", kind: "limits",
				body: "- &limit {value: 5}\n- {<<: *limit, value: 6}", want: []OverviewProblem{{2, merged}},
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				problems := &OverviewValidationError{}
				validateOverviewValues(tc.body, 1, problems)
				validateOverviewComponent(tc.kind, tc.body, 1, problems)
				if !slices.Equal(problems.Problems, tc.want) {
					t.Fatalf("problems = %v, want %v", problems.Problems, tc.want)
				}
			})
		}
	})
	t.Run("Should read ADRs from literal paths and honor canceled reads", func(t *testing.T) {
		t.Parallel()
		dir := filepath.Join(t.TempDir(), "spec[review]")
		if err := os.Rename(overviewFixture(t), dir); err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(dir, "adrs", "notes.md"), 0o700); err != nil {
			t.Fatal(err)
		}
		docs, _, err := overviewDocuments(t.Context(), dir)
		if err != nil || len(docs["adrs/ADR-001.md"]) == 0 {
			t.Fatalf("documents = %v, error = %v", docs, err)
		}
		if _, _, err := overviewDocuments(t.Context(), t.TempDir()); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, _, err := overviewDocuments(ctx, dir); !errors.Is(err, context.Canceled) {
			t.Fatalf("read error = %v", err)
		}
		if _, _, err := overviewADRNames(ctx, dir); !errors.Is(err, context.Canceled) {
			t.Fatalf("ADR list error = %v", err)
		}
		if _, _, err := prepareOverviewStamp(
			ctx,
			filepath.Join(dir, "_overview.html"),
			nil,
			docs,
			false,
		); !errors.Is(
			err,
			context.Canceled,
		) {
			t.Fatalf("stamp error = %v", err)
		}
		if _, err := RenderOverview(ctx, dir, dir, false); !errors.Is(err, context.Canceled) {
			t.Fatalf("render error = %v", err)
		}
	})
	t.Run("Should bound range endpoints before expansion", func(t *testing.T) {
		t.Parallel()
		for _, token := range []string{
			"UT-00000000000000000001–UT-00000000000000000003",
			"UT-001–UT-00000000000000000003", "UT-001–UT-10002",
		} {
			if ids := overviewIDs(token); len(ids) != 2 {
				t.Fatalf("range %q expanded to %d IDs", token, len(ids))
			}
		}
	})
	t.Run("Should retain partial test IDs with explicit unknown markers", func(t *testing.T) {
		t.Parallel()
		for _, marker := range []string{"TBD", "tba", "Pending", "?", "UNKNOWN", "normal description", "normal description?"} {
			docs := map[string][]byte{
				"_tests.md":  []byte("UT-001"),
				"_slices.md": []byte(twoPartPlan + "\n| Slice | Tests |\n| S1 | UT-001, " + marker + " |\n"),
			}
			facts, _ := collectOverviewFacts("spec", docs)
			if facts.Slices[0].Tests.Unit != 1 || facts.Slices[0].TestsKnown != strings.HasPrefix(marker, "normal") {
				t.Fatalf("marker %q: %+v", marker, facts.Slices[0])
			}
		}
	})
	t.Run("Should decode normal text without decoding code spans", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct{ source, title, anchor string }{
			{"Costs &amp; limits", "Costs & limits", "costs--limits"},
			{"Copyright &copy", "Copyright &copy", "copyright-copy"},
			{"Copyright &copy;", "Copyright ©", "copyright-"},
			{"Costs &#38; limits", "Costs & limits", "costs--limits"},
			{"&#38;copy; limits", "&copy; limits", "copy-limits"},
			{`\# &#38;copy; limits`, "# &copy; limits", "-copy-limits"},
			{`Costs \* limits`, "Costs * limits", "costs--limits"},
			{"`&amp;` limits", "&amp; limits", "amp-limits"},
			{`Costs \&amp; limits`, "Costs &amp; limits", "costs-amp-limits"},
		} {
			t.Run("Should decode "+tc.source, func(t *testing.T) {
				adr := readOverviewADR("adrs/ADR-001.md", "# "+tc.source+"\n")
				anchors := overviewAnchors([]byte("# " + tc.source + "\n"))
				if adr.Title != tc.title || len(anchors) != 1 || anchors[0] != tc.anchor {
					t.Fatalf("source %q: title %q, anchors %v", tc.source, adr.Title, anchors)
				}
			})
		}
	})
	t.Run("Should report malformed timeline events and limits at their lines", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			kind, content string
			firstLine     int
		}{
			{"timeline", "- label: row\n  events:\n    - {text: Missing}\n    - {text: Missing too}", 22},
			{"limits", "- null\n- scalar", 20},
		} {
			problems := &OverviewValidationError{}
			validateOverviewComponent(tc.kind, tc.content, 20, problems)
			if len(problems.Problems) != 2 || problems.Problems[0].Line != tc.firstLine ||
				problems.Problems[1].Line != tc.firstLine+1 {
				t.Fatalf("%s: %v", tc.kind, problems)
			}
		}
	})
	t.Run("Should decode YAML limit numbers and reject unsafe magnitudes", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			body  string
			valid bool
		}{
			{"- {value: 1_000, min: 0x10, max: 0x1000}", true},
			{"- {value: 1e15, min: -1e15, max: 1e15}", true},
			{"- {value: 1e16}", false}, {"- {value: .inf}", false},
			{"- {value: 1, min: -1e16, max: 10}", false},
			{"- {value: 1, min: 0, max: 1e16}", false},
		} {
			problems := &OverviewValidationError{}
			validateOverviewValues(tc.body, 1, problems)
			validateOverviewComponent("limits", tc.body, 1, problems)
			if (len(problems.Problems) == 0) != tc.valid {
				t.Fatalf("%s: %v", tc.body, problems)
			}
		}
	})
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
		docs, _, err := overviewDocuments(t.Context(), dir)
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
		docs, _, err := overviewDocuments(t.Context(), dir)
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
		docs, _, err := overviewDocuments(t.Context(), dir)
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
		docs, _, err := overviewDocuments(t.Context(), dir)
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
		docs, _, err := overviewDocuments(t.Context(), dir)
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
