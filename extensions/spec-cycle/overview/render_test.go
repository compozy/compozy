package overview_test

import (
	"bytes"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/compozy/compozy/extensions/spec-cycle/overview"
	"github.com/compozy/compozy/sdk/go/panel"
)

// messages loads the extension catalogs, as the extension root package embeds them.
var messages = sync.OnceValue(func() *panel.Messages {
	return panel.MustLoadMessages(os.DirFS(".."))
})

const hostile = `<script>alert(1)</script><img src=x onerror=alert(2)><iframe src="https://evil.test"></iframe>` +
	`<style>body{display:none}</style> [run](javascript:alert(3)) [data](data:text/html,x) ` +
	`![pixel](https://evil.test/p.png) <javascript:alert(9)> [proto](//evil.test/x)`

func render(t *testing.T, page *overview.Page) string {
	t.Helper()
	var out bytes.Buffer
	if err := overview.Render(&out, messages(), page); err != nil {
		t.Fatalf("Render() error = %v", err)
	}
	return out.String()
}

func samplePage(lang string) *overview.Page {
	return &overview.Page{
		Title:   "Go back in a session",
		Summary: "You pick an old message and return to the point before it.",
		Lang:    lang,
		Stamp:   "v1:abc",
		Groups: []overview.Group{{Title: "Understand", Sections: []overview.Section{
			{ID: "problem", Title: "The problem", Blocks: []overview.Block{
				{Compare: &overview.Compare{Rows: []overview.CompareRow{{Before: "Old", After: "New"}}}},
			}},
			{ID: "delivery", Title: "Delivery", Blocks: []overview.Block{{Delivery: []overview.SliceLabel{}}}},
		}}},
		Facts: overview.Facts{
			Slug:       "2026-12-17-rewind",
			PlanOK:     true,
			TestsKnown: true,
			Tests:      overview.TestCount{Unit: 3},
			Slices: []overview.Slice{
				{ID: "S1", Label: "Rewind the chat", Wave: 1, TestsKnown: true, Tests: overview.TestCount{Unit: 1}},
				{ID: "S2", Label: "Restore files", Wave: 2, TestsKnown: true, Tests: overview.TestCount{Unit: 2}},
			},
			Files: []overview.File{{Name: "_spec.md", Href: "_spec.md", Words: 1234}},
		},
	}
}

func TestRenderSafety(t *testing.T) {
	t.Parallel()
	page := samplePage("en")
	page.Title = hostile
	page.Summary = hostile
	page.Stamp = `"><script>alert(4)</script>`
	page.Stale = []string{hostile}
	page.Lead = []overview.Block{
		{Prose: hostile + "\n\n<div onclick=alert(5)>block</div>\n"},
		{Facts: []overview.Fact{{Icon: "not-an-icon", Title: hostile, Text: hostile}}},
		{Tabs: []overview.Tab{{Label: hostile, Code: "</code></pre><script>alert(6)</script>", Text: hostile}}},
		{Callout: &overview.Callout{Title: hostile, Text: hostile}},
	}
	page.Groups[0].Sections[0].Sources = []overview.Source{
		{Label: "spec", Href: "javascript:alert(7)"},
		{Label: "rules", Href: "_spec.md#business-rules"},
	}
	page.Facts.ADRs = []overview.ADR{{ID: "ADR-001", Title: hostile, Href: "javascript:alert(8)"}}
	out := render(t, page)

	t.Run("Should show authored markup as text", func(t *testing.T) {
		t.Parallel()
		for _, element := range []string{"<script", "<img", "<iframe", "<div onclick", "<object", "<form", "<base"} {
			if strings.Contains(strings.ToLower(out), element) {
				t.Errorf("output contains authored element %q", element)
			}
		}
		if got := strings.Count(out, "<style>"); got != 1 {
			t.Errorf("style elements = %d, want only the page style sheet", got)
		}
		if !strings.Contains(out, "&lt;script&gt;alert(1)&lt;/script&gt;") {
			t.Error("hostile markup is not visible as escaped text")
		}
	})
	t.Run("Should keep only safe link targets", func(t *testing.T) {
		t.Parallel()
		for _, target := range []string{"javascript:", "data:text/html", "//evil.test", "https://evil.test"} {
			if strings.Contains(out, `href="`+target) {
				t.Errorf("output links to unsafe target %q", target)
			}
		}
		if !strings.Contains(out, `href="_spec.md#business-rules"`) {
			t.Error("safe relative source link is missing")
		}
	})
	t.Run("Should escape the stamp in its meta element", func(t *testing.T) {
		t.Parallel()
		if !strings.Contains(
			out,
			`<meta name="spec-cycle-stamp" content="&#34;&gt;&lt;script&gt;alert(4)&lt;/script&gt;">`,
		) {
			t.Error("stamp meta element is missing or not escaped")
		}
	})
}

func TestRenderSelfContained(t *testing.T) {
	t.Parallel()
	t.Run("Should load nothing from outside the document", func(t *testing.T) {
		t.Parallel()
		page := samplePage("en")
		page.Lead = []overview.Block{{Prose: "![pixel](https://evil.test/p.png) and [site](https://example.com)"}}
		out := render(t, page)
		for _, forbidden := range []string{"<script", " src=", "<link", "@import", "<iframe"} {
			if strings.Contains(out, forbidden) {
				t.Errorf("output contains %q", forbidden)
			}
		}
		for _, match := range regexp.MustCompile(`url\(([^)]{0,12})`).FindAllStringSubmatch(out, -1) {
			if !strings.HasPrefix(match[1], "data:") {
				t.Errorf("style sheet loads %q", match[0])
			}
		}
		if !strings.Contains(out, "url(data:font/woff2;base64,") {
			t.Error("Figtree is not embedded as a data URL")
		}
		if !strings.Contains(out, `<a href="https://example.com">site</a>`) {
			t.Error("a web link must stay a link")
		}
	})
}

func TestRenderUnknownFacts(t *testing.T) {
	t.Parallel()
	t.Run("Should say the plan is unknown when the slice plan could not be read", func(t *testing.T) {
		t.Parallel()
		page := samplePage("en")
		page.Facts.PlanOK = false
		out := render(t, page)
		if !strings.Contains(out, "The delivery plan is not available.") {
			t.Error("missing unknown plan notice")
		}
		if strings.Contains(out, "0 tests") || strings.Contains(out, "0 slices") {
			t.Error("an unknown plan is shown as zero")
		}
	})
	t.Run("Should say the tests are unknown for a slice without a test list", func(t *testing.T) {
		t.Parallel()
		page := samplePage("en")
		page.Facts.Slices[1] = overview.Slice{ID: "S2", Label: "Restore files", Wave: 2}
		out := render(t, page)
		if !strings.Contains(out, "Tests not known") || !strings.Contains(out, "Some slices do not list their tests.") {
			t.Error("missing unknown test notice")
		}
		if !strings.Contains(out, "3 tests in total.") {
			t.Error("the road total must still come from the test document")
		}
		if strings.Contains(out, "0 tests") {
			t.Error("unknown tests are shown as zero")
		}
	})
	t.Run("Should show the test cell text of a slice that names no test ID", func(t *testing.T) {
		t.Parallel()
		page := samplePage("en")
		page.Facts.Slices[1] = overview.Slice{
			ID:        "S2",
			Label:     "Restore files",
			Wave:      2,
			TestsNote: "Integrated QA walk (`RT-rewind`)",
		}
		out := render(t, page)
		if !strings.Contains(out, "Integrated QA walk (<code>RT-rewind</code>)") {
			t.Error("the slice must show its test cell text")
		}
		if strings.Contains(out, "Tests not known") || strings.Contains(out, "Some slices do not list their tests.") {
			t.Error("a slice with a note is reported as a slice without a test list")
		}
	})
	t.Run("Should not count tests when the test plan could not be read", func(t *testing.T) {
		t.Parallel()
		page := samplePage("en")
		page.Facts.TestsKnown = false
		page.Facts.Tests = overview.TestCount{}
		out := render(t, page)
		if !strings.Contains(out, "The test document is missing or could not be read") {
			t.Error("the road must name the missing test document as the cause")
		}
		if strings.Contains(out, "Some slices do not list their tests") {
			t.Error("the road blames the slices for a missing test document")
		}
		if strings.Contains(out, "0 tests") || strings.Contains(out, "tests in total") {
			t.Error("an unknown test plan is shown as a count")
		}
	})
	t.Run("Should show a number instead of squares above the square limit", func(t *testing.T) {
		t.Parallel()
		page := samplePage("en")
		page.Facts.Slices[0].Tests = overview.TestCount{Unit: 40}
		out := render(t, page)
		if !strings.Contains(out, "<strong>40</strong>") || strings.Count(out, `<i class="u ut">`) != 2+1 {
			t.Error("a large slice must show its count and no squares")
		}
	})
}

func TestRenderLanguage(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		lang string
		want []string
	}{
		{
			name: "Should use English text and plurals for an English page",
			lang: "en",
			want: []string{`<html lang="en">`, "Today", "1 test:", "2 tests:", "1,234 words", "Wave 1"},
		},
		{
			name: "Should use Brazilian Portuguese text, plurals and numbers for a Portuguese page",
			lang: "pt-BR",
			want: []string{`<html lang="pt-BR">`, "Hoje", "1 teste:", "2 testes:", "1.234 palavras", "Onda 1"},
		},
		{
			name: "Should fall back to English and keep the authored language tag",
			lang: "fr-CA",
			want: []string{`<html lang="fr-CA">`, "Today", "Contents"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			out := render(t, samplePage(tt.lang))
			for _, want := range tt.want {
				if !strings.Contains(out, want) {
					t.Errorf("output does not contain %q", want)
				}
			}
		})
	}
}

func TestKnownIcon(t *testing.T) {
	t.Parallel()
	t.Run("Should accept embedded icons and reject other names", func(t *testing.T) {
		t.Parallel()
		for _, name := range []string{"undo-2", "check", "triangle-alert", "lock-open"} {
			if !overview.KnownIcon(name) {
				t.Errorf("KnownIcon(%q) = false", name)
			}
		}
		for _, name := range []string{"", "unlock", "<svg>", "Check"} {
			if overview.KnownIcon(name) {
				t.Errorf("KnownIcon(%q) = true", name)
			}
		}
	})
	t.Run("Should reject a nil page or catalog", func(t *testing.T) {
		t.Parallel()
		err := overview.Render(&bytes.Buffer{}, messages(), nil)
		if err == nil || err.Error() != "overview: render: nil page" {
			t.Fatalf("Render with a nil page error = %v, want overview: render: nil page", err)
		}
		err = overview.Render(&bytes.Buffer{}, nil, &overview.Page{})
		if err == nil || err.Error() != "overview: render: nil messages" {
			t.Fatalf("Render with nil messages error = %v, want overview: render: nil messages", err)
		}
	})
}

func TestRenderDelivery(t *testing.T) {
	t.Parallel()
	t.Run("Should count a test shared by two slices once and name the tests without a slice", func(t *testing.T) {
		t.Parallel()
		page := samplePage("en")
		page.Facts.Tests = overview.TestCount{Unit: 4}
		page.Facts.Slices = []overview.Slice{
			{ID: "S1", Label: "First", Wave: 1, TestsKnown: true, Tests: overview.TestCount{Unit: 3}},
			{ID: "S2", Label: "Second", Wave: 1, TestsKnown: true, Tests: overview.TestCount{Unit: 2}},
		}
		out := render(t, page)
		if !strings.Contains(out, "4 tests in total.") || strings.Contains(out, "5 tests in total.") {
			t.Error("the road total must be the unique count of the test document, not the slice sum")
		}
		if strings.Contains(out, "not in a slice") {
			t.Error("the road names unlinked tests when there are none")
		}
		page.Facts.Unlinked = 1
		if out := render(t, page); !strings.Contains(out, "1 test is not in a slice.") {
			t.Error("the road must say how many tests have no slice")
		}
	})
	t.Run("Should group slices by wave and keep the plan order inside a wave", func(t *testing.T) {
		t.Parallel()
		page := samplePage("en")
		page.Facts.Slices = []overview.Slice{
			{ID: "S1", Label: "First", Wave: 2, TestsKnown: true},
			{ID: "S2", Label: "Second", Wave: 1, TestsKnown: true},
			{ID: "S3", Label: "Third", Wave: 2, TestsKnown: true},
			{ID: "S4", Label: "Fourth", Wave: 1, TestsKnown: true},
		}
		out := render(t, page)
		if strings.Count(out, "Wave 1") != 1 || strings.Count(out, "Wave 2") != 1 {
			t.Fatal("each wave must have one label")
		}
		order := []string{"Wave 1", "Second", "Fourth", "Wave 2", "First", "Third"}
		last := -1
		for _, text := range order {
			index := strings.Index(out, text)
			if index <= last {
				t.Fatalf("%q is out of order", text)
			}
			last = index
		}
	})
}

func TestRenderBlocks(t *testing.T) {
	t.Parallel()
	t.Run("Should draw a turn with the agent reply and a plain item as one row", func(t *testing.T) {
		t.Parallel()
		page := samplePage("en")
		page.Lead = []overview.Block{{Change: &overview.Change{
			Before: overview.ChangeSide{Items: []overview.Item{
				{Text: "Make the list faster", Detail: "Changed 3 files", Turn: true},
				{Icon: "file", Text: "tokens.css", Detail: "Modified"},
			}},
		}}}
		out := render(t, page)
		if strings.Count(out, `<li class="turn`) != 1 || !strings.Contains(out, `<div class="ag">`) {
			t.Error("a turn must show the message and the agent reply")
		}
		if !strings.Contains(out, "tokens.css") || strings.Count(out, `<div class="ag">`) != 1 {
			t.Error("a plain item must not show an agent reply")
		}
	})
	t.Run("Should name the tone in words and with an icon, not only with color", func(t *testing.T) {
		t.Parallel()
		for lang, want := range map[string]string{"en": "Problem: ", "pt-BR": "Problema: "} {
			page := samplePage(lang)
			page.Lead = []overview.Block{
				{Change: &overview.Change{Before: overview.ChangeSide{Items: []overview.Item{
					{Text: "tokens.css", Detail: "Modified", Tone: overview.ToneBad},
				}}}},
				{
					Timeline: []overview.Lane{
						{Label: "Lead", Events: []overview.Event{{At: 1, Text: "Asks", Tone: overview.ToneBad}}},
					},
				},
			}
			out := render(t, page)
			if got := strings.Count(out, `<span class="sr">`+want+`</span>`); got != 2 {
				t.Errorf("%s output names the tone %d times, want 2", lang, got)
			}
			if !strings.Contains(out, `<li class="row no"><span><svg`) {
				t.Errorf("%s row without an icon must show the tone icon", lang)
			}
		}
	})
	t.Run("Should list every ADR when a decisions block explains none", func(t *testing.T) {
		t.Parallel()
		page := samplePage("en")
		page.Lead = []overview.Block{{Decisions: []overview.Decision{}}}
		page.Facts.ADRs = []overview.ADR{
			{ID: "ADR-001", Title: "Copies live outside the repository", Status: "Accepted", Href: "adrs/adr-001.md"},
			{ID: "ADR-002", Title: "Rewind has no undo", Status: "Proposed"},
		}
		out := render(t, page)
		for _, want := range []string{
			"Decision records", "ADR-001", "Copies live outside the repository", "Accepted", "ADR-002", "Proposed",
		} {
			if !strings.Contains(out, want) {
				t.Errorf("output does not contain %q", want)
			}
		}
		if strings.Contains(out, "Other decisions") {
			t.Error("the list heading must not say other when no ADR is explained")
		}
		page.Facts.ADRs = nil
		if out := render(t, page); strings.Contains(out, `class="adrs"`) || strings.Contains(out, "Decision records") {
			t.Error("a decisions block without ADRs must render nothing")
		}
	})
	t.Run("Should draw a marker after the last item with its text and arrow", func(t *testing.T) {
		t.Parallel()
		page := samplePage("en")
		page.Lead = []overview.Block{{Strip: &overview.Strip{
			Items:  []overview.StripItem{{Label: "Before"}, {Label: "After"}},
			Marker: &overview.StripMarker{After: 2, Text: "The chat continues here"},
			Arrow:  &overview.StripArrow{From: 1, Text: "Go back"},
		}}}
		out := render(t, page)
		for _, want := range []string{"The chat continues here", "Go back", `class="arc`} {
			if !strings.Contains(out, want) {
				t.Errorf("output does not contain %q", want)
			}
		}
	})
	t.Run("Should show authored limit labels instead of the base numbers", func(t *testing.T) {
		t.Parallel()
		low, high := 65536.0, 67108864.0
		page := samplePage("en")
		page.Lead = []overview.Block{{Limits: []overview.Limit{{
			Label: "New file size", Value: 2097152, Min: &low, Max: &high,
			ValueLabel: "2 MB", MinLabel: "64 KB", MaxLabel: "64 MB",
		}}}}
		out := render(t, page)
		for _, want := range []string{"2 MB", "64 KB", "64 MB"} {
			if !strings.Contains(out, want) {
				t.Errorf("output does not contain %q", want)
			}
		}
		if strings.Contains(out, "2097152") || strings.Contains(out, "2,097,152") {
			t.Error("the base value must not show when a label is set")
		}
	})
	t.Run("Should introduce each phase failure in the page language", func(t *testing.T) {
		t.Parallel()
		for lang, want := range map[string]string{"en": "Failed here?", "pt-BR": "Falhou aqui?"} {
			page := samplePage(lang)
			page.Lead = []overview.Block{{Phases: []overview.Phase{{
				Title: "Restore", Steps: []string{"Restore the files"},
				Failure: overview.Outcome{Title: "The files go back", Tone: overview.ToneWarn},
			}}}}
			if out := render(t, page); !strings.Contains(out, want+" The files go back") {
				t.Errorf("%s output does not contain %q before the failure title", lang, want)
			}
		}
	})
}
