package searchtext

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestParse(t *testing.T) {
	t.Parallel()

	word := func(text string) Term { return Term{Text: text} }
	phrase := func(text string) Term { return Term{Text: text, Phrase: true} }
	for _, tc := range []struct {
		name string
		raw  string
		want Query
	}{
		{name: "Should return nothing for blank text", raw: " \t\n "},
		{
			name: "Should split words at any space and fold them",
			raw:  "  Flaky\tPlaywright\u00a0MIGRAÇÃO ",
			want: Query{Terms: []Term{word("flaky"), word("playwright"), word("migracao")}},
		},
		{
			name: "Should keep a quoted phrase as one term",
			raw:  `ci "Merge  Queue" red`,
			want: Query{Terms: []Term{word("ci"), phrase("merge  queue"), word("red")}},
		},
		{
			name: "Should read a quote without its pair as text",
			raw:  `ci "merge queue`,
			want: Query{Terms: []Term{word("ci"), word(`"merge`), word("queue")}},
		},
		{
			name: "Should read a quote inside a word as text",
			raw:  `5" disk "two words"`,
			want: Query{Terms: []Term{word(`5"`), word("disk"), phrase("two words")}},
		},
		{
			name: "Should read an empty phrase as text",
			raw:  `"" x`,
			want: Query{Terms: []Term{word(`""`), word("x")}},
		},
		{
			name: "Should read each filter key in any case and keep the value as typed",
			raw: `from:me Project:Compozy agent:maestro before:2026-12-01 after:7d ` +
				`is:archived file:Tokens.css cmd:"make gate" flaky`,
			want: Query{
				Terms: []Term{word("flaky")},
				Filters: []Filter{
					{Key: "from", Value: "me"},
					{Key: "project", Value: "Compozy"},
					{Key: "agent", Value: "maestro"},
					{Key: "before", Value: "2026-12-01"},
					{Key: "after", Value: "7d"},
					{Key: "is", Value: "archived"},
					{Key: "file", Value: "Tokens.css"},
					{Key: "cmd", Value: "make gate"},
				},
			},
		},
		{
			name: "Should keep a filter without a value",
			raw:  `from: cmd:"" me`,
			want: Query{Terms: []Term{word("me")}, Filters: []Filter{{Key: "from"}, {Key: "cmd"}}},
		},
		{
			name: "Should read an unknown key and a URL as text",
			raw:  "fix:tests https://compozy.com/a?b=c",
			want: Query{Terms: []Term{word("fix:tests"), word("https://compozy.com/a?b=c")}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := Parse(tc.raw)
			if err != nil {
				t.Fatalf("Parse(%q) error = %v", tc.raw, err)
			}
			if !slices.Equal(got.Terms, tc.want.Terms) || !slices.Equal(got.Filters, tc.want.Filters) {
				t.Fatalf("Parse(%q) = %+v, want %+v", tc.raw, got, tc.want)
			}
		})
	}

	t.Run("Should reject text that is not valid UTF-8", func(t *testing.T) {
		t.Parallel()
		if _, err := Parse("a\xff"); !errors.Is(err, ErrInvalidText) {
			t.Fatalf("Parse() error = %v, want ErrInvalidText", err)
		}
	})

	t.Run("Should read filters as text when only words are wanted", func(t *testing.T) {
		t.Parallel()
		want := []Term{word("from:me"), word(`cmd:"make`), word(`gate"`), phrase("a b")}
		if got := Words(`from:me cmd:"make gate" "a b"`); !slices.Equal(got, want) {
			t.Fatalf("Words() = %+v, want %+v", got, want)
		}
	})
}

func TestFold(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ name, text, want string }{
		{name: "Should fold composed accents and case", text: "MIGRAÇÃO", want: "migracao"},
		{name: "Should fold decomposed accents", text: "Migrac\u0327a\u0303o", want: "migracao"},
		{
			name: "Should retain plain ASCII around upper case and combining marks",
			text: "Team A\u0301BC and Δx/DB", want: "team abc and δx/db",
		},
		{name: "Should fold a letter with two accents", text: "Tiếng Việt", want: "tieng viet"},
		{name: "Should fold every form of sigma and a dotted capital I", text: "ΟΣ ος İ", want: "οσ οσ i"},
		{name: "Should compose Hangul", text: "\u1112\u1161\u11ab", want: "한"},
		{name: "Should keep a mark that spells another letter", text: "か\u3099", want: "が"},
		{name: "Should keep emoji, punctuation and wildcards", text: "🚀 100%_*\"", want: "🚀 100%_*\""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := Fold(tc.text); got != tc.want {
				t.Fatalf("Fold(%q) = %q, want %q", tc.text, got, tc.want)
			}
		})
	}

	// Invariant: a search can only gain matches, so a part of a text always has a key inside its key.
	t.Run("Should keep the key of each part inside the key of the text", func(t *testing.T) {
		t.Parallel()
		for _, text := range []string{"Migração ΟΣ İ", "Migrac\u0327a\u0303o", "한글 \u1112\u1161\u11ab", "か\u3099き 🚀"} {
			runes := []rune(text)
			for from := range runes {
				for to := from + 1; to <= len(runes); to++ {
					part := string(runes[from:to])
					if !strings.Contains(MatchKey(text), MatchKey(part)) {
						t.Fatalf("MatchKey(%q) is not inside MatchKey(%q)", part, text)
					}
				}
			}
		}
	})
}

func TestSegments(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		text  string
		query string
		want  []Segment
	}{
		{name: "Should return no segment for empty text", query: "a"},
		{
			name: "Should return one segment without a match", text: "Nothing here", query: "flaky",
			want: []Segment{{Text: "Nothing here"}},
		},
		{
			name: "Should mark each word in any order", text: "Playwright is FLAKY", query: "flaky playwright",
			want: []Segment{{Text: "Playwright", Hit: true}, {Text: " is "}, {Text: "FLAKY", Hit: true}},
		},
		{
			name: "Should mark composed accents at their original offsets",
			text: "Ação: migração ok", query: "migracao",
			want: []Segment{{Text: "Ação: "}, {Text: "migração", Hit: true}, {Text: " ok"}},
		},
		{
			name: "Should mark decomposed accents with their letters",
			text: "ac\u0327a\u0303o fim", query: "ação",
			want: []Segment{{Text: "ac\u0327a\u0303o", Hit: true}, {Text: " fim"}},
		},
		{
			name: "Should keep offsets when folding makes the text shorter", text: "İİ Kelvin \u212a", query: "k",
			want: []Segment{{Text: "İİ "}, {Text: "K", Hit: true}, {Text: "elvin "}, {Text: "\u212a", Hit: true}},
		},
		{
			name: "Should join matches that overlap or touch", text: "worktree", query: "work orkt ree",
			want: []Segment{{Text: "worktree", Hit: true}},
		},
		{
			name: "Should match inside text without spaces", text: "検索結果を表示", query: "結果",
			want: []Segment{{Text: "検索"}, {Text: "結果", Hit: true}, {Text: "を表示"}},
		},
		{
			name: "Should not split an emoji from its variation mark", text: "I ❤\ufe0f Go 🚀", query: "❤ 🚀",
			want: []Segment{{Text: "I "}, {Text: "❤\ufe0f", Hit: true}, {Text: " Go "}, {Text: "🚀", Hit: true}},
		},
		{
			name: "Should mark only the exact phrase", text: "queue the merge queue", query: `"merge queue"`,
			want: []Segment{{Text: "queue the "}, {Text: "merge queue", Hit: true}},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := Segments(tc.text, Words(tc.query), 0)
			if !slices.Equal(got, tc.want) {
				t.Fatalf("Segments(%q, %q) = %+v, want %+v", tc.text, tc.query, got, tc.want)
			}
			if joined := joinSegments(got); joined != tc.text {
				t.Fatalf("joined segments = %q, want %q", joined, tc.text)
			}
		})
	}

	before, after := strings.Repeat("ação ", 200), strings.Repeat(" e\u0301 fim", 200)
	for _, tc := range []struct {
		name, text, query string
		wantHit           bool
	}{
		{
			name: "Should cut around a match in the middle", text: before + "PLAYWRIGHT" + after,
			query: "playwright", wantHit: true,
		},
		{name: "Should cut around a match at the end", text: before + "playwright", query: "playwright", wantHit: true},
		{name: "Should cut around a match at the start", text: "playwright" + after, query: "playwright", wantHit: true},
		{name: "Should cut from the start without a match", text: before, query: "playwright"},
		{name: "Should not cut a flag in half", text: "x" + strings.Repeat("🇧🇷", 40), query: "playwright"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const limit = 40
			got := Segments(tc.text, Words(tc.query), limit)
			joined := joinSegments(got)
			if !strings.Contains(tc.text, joined) {
				t.Fatalf("joined segments %q are not a part of the text", joined)
			}
			// Only a mark at an edge can make the cut shorter than the limit.
			if size := utf8.RuneCountInString(joined); size > limit || size < limit-2 {
				t.Fatalf("cut has %d characters, want about %d: %q", size, limit, joined)
			}
			if continues(joined) {
				t.Fatalf("cut %q starts with a mark", joined)
			}
			if flags := strings.Count(joined, "🇧🇷"); strings.ContainsFunc(joined, isRegionalIndicator) &&
				joined != "x"+strings.Repeat("🇧🇷", flags) {
				t.Fatalf("cut %q has a half of a flag", joined)
			}
			hit := slices.ContainsFunc(got, func(segment Segment) bool {
				return segment.Hit && strings.EqualFold(segment.Text, tc.query)
			})
			if hit != tc.wantHit {
				t.Fatalf("Segments() = %+v, hit = %v, want %v", got, hit, tc.wantHit)
			}
		})
	}
}

func TestSnippet(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, text, query string
		limit             int
		want              string
		wantHits          []string
	}{
		{
			name: "Should keep a short text on one line", text: " the\nflaky\ttest ", query: "flaky", limit: 160,
			want: "the flaky test", wantHits: []string{"flaky"},
		},
		{name: "Should return nothing for empty text", text: " \n ", query: "flaky", limit: 160},
		{name: "Should return nothing for a text of marks", text: "```\n****\n```", query: "flaky", limit: 160},
		{
			name: "Should keep the start of a text without a match", text: "one two three", query: "flaky", limit: 7,
			want: "one two…",
		},
		{
			name: "Should keep a lead of 18 characters", text: "123456 89 12345678flaky", query: "flaky", limit: 160,
			want: "123456 89 12345678flaky", wantHits: []string{"flaky"},
		},
		{
			name: "Should start at a word near the match in a text below the limit",
			text: strings.Repeat("filler ", 15) + "thus the worker is flaky again", query: "flaky", limit: 200,
			want: "…the worker is flaky again", wantHits: []string{"flaky"},
		},
		{
			name: "Should apply the limit from the new start",
			text: strings.Repeat("filler ", 40) + "so the worker is flaky again and again", query: "flaky", limit: 26,
			want: "…so the worker is flaky aga…", wantHits: []string{"flaky"},
		},
		{
			name: "Should start at the match after a long word", text: strings.Repeat("x", 30) + " flaky", query: "flaky",
			limit: 160, want: "…flaky", wantHits: []string{"flaky"},
		},
		{
			name: "Should cut between characters without a word boundary",
			text: strings.Repeat("検", 30) + "結果", query: "結果", limit: 160,
			want: "…" + strings.Repeat("検", 18) + "結果", wantHits: []string{"結果"},
		},
		{
			name: "Should not split a combined accent at the start",
			text: strings.Repeat("y", 9) + "e\u0301" + strings.Repeat("x", 17) + "flaky", query: "flaky", limit: 160,
			want: "…" + strings.Repeat("x", 17) + "flaky", wantHits: []string{"flaky"},
		},
		{
			name: "Should not split a joined emoji at the start",
			text: strings.Repeat("y", 9) + "👩\u200d💻" + strings.Repeat("x", 17) + "flaky", query: "flaky", limit: 160,
			want: "…" + strings.Repeat("x", 17) + "flaky", wantHits: []string{"flaky"},
		},
		{
			name: "Should not split a combined accent at the end", text: "flaky xe\u0301 end", query: "flaky", limit: 8,
			want: "flaky x…", wantHits: []string{"flaky"},
		},
		{
			name:  "Should not split a flag at the end",
			text:  "flaky " + strings.Repeat("x", 153) + "🇧🇷 end",
			query: "flaky", limit: 160, want: "flaky " + strings.Repeat("x", 153) + "…", wantHits: []string{"flaky"},
		},
		{
			name: "Should keep a complete flag before a flag that does not fit", text: "flaky 🇧🇷🇺🇸", query: "flaky",
			limit: 9, want: "flaky 🇧🇷…", wantHits: []string{"flaky"},
		},
		{
			name: "Should not split a flag at the start",
			text: strings.Repeat("y", 9) + "🇧🇷" + strings.Repeat("x", 17) + "flaky", query: "flaky", limit: 160,
			want: "…" + strings.Repeat("x", 17) + "flaky", wantHits: []string{"flaky"},
		},
		{
			name: "Should give the space of the lead to a long match", text: "aaaa bbbb playwright cccc", query: "playwright",
			limit: 12, want: "…playwright c…", wantHits: []string{"playwright"},
		},
		{
			name: "Should mark the end after a match", text: "a flaky", query: "flaky", limit: 5,
			want: "…flaky", wantHits: []string{"flaky"},
		},
		{
			name: "Should leave out a match that starts at the limit", text: "flaky is flaky", query: "flaky", limit: 9,
			want: "flaky is …", wantHits: []string{"flaky"},
		},
		{
			name: "Should cut a match that is longer than the limit", text: "playwright", query: "playwright", limit: 4,
			want: "play…", wantHits: []string{"play"},
		},
		{
			name: "Should mark every match", text: "Playwright is **FLAKY**", query: "flaky playwright", limit: 160,
			want: "Playwright is FLAKY", wantHits: []string{"Playwright", "FLAKY"},
		},
		{
			name: "Should remove backticks and bold marks", text: "**Run** `make gate` for a_b and *.go", query: "gate",
			limit: 160, want: "Run make gate for a_b and *.go", wantHits: []string{"gate"},
		},
		{
			name: "Should keep a path pattern", text: "src/**/x", query: "src", limit: 160,
			want: "src/**/x", wantHits: []string{"src"},
		},
		{
			name:  "Should keep path patterns beside bold text",
			text:  "**Only** `src/**`, lib/** and **/*.go (**not** **a/**/b**)",
			query: "only", limit: 160, want: "Only src/**, lib/** and **/*.go (not a/**/b)", wantHits: []string{"Only"},
		},
		{
			name: "Should remove bold marks around a path", text: "**src/** and **/etc/hosts** and **a**/**b**",
			query: "hosts", limit: 160, want: "src/ and /etc/hosts and a/b", wantHits: []string{"hosts"},
		},
		{
			name: "Should count the lead without the marks", text: "`a` `b` `c` `d` `e` flaky", query: "flaky",
			limit: 160, want: "a b c d e flaky", wantHits: []string{"flaky"},
		},
		{
			name: "Should keep the marks when a term has a backtick", text: "run `make` **now**", query: "`make`",
			limit: 160, want: "run `make` **now**", wantHits: []string{"`make`"},
		},
		{
			name: "Should keep the marks when a term has an asterisk", text: "match a**b here", query: "a*",
			limit: 160, want: "match a**b here", wantHits: []string{"a*"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, segments := Snippet(tc.text, Words(tc.query), tc.limit)
			if got != tc.want {
				t.Fatalf("Snippet() = %q, want %q", got, tc.want)
			}
			if joined := joinSegments(segments); joined != got {
				t.Fatalf("joined segments = %q, want the snippet %q", joined, got)
			}
			var hits []string
			for _, segment := range segments {
				if segment.Hit {
					hits = append(hits, segment.Text)
				}
			}
			if !slices.Equal(hits, tc.wantHits) {
				t.Fatalf("matches = %q, want %q", hits, tc.wantHits)
			}
		})
	}
}

func joinSegments(segments []Segment) string {
	var joined strings.Builder
	for _, segment := range segments {
		joined.WriteString(segment.Text)
	}
	return joined.String()
}
