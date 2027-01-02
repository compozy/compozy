package agentmemory

import (
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/compozy/compozy/internal/redact"
)

const maxJoins = 10

// Candidate is the only data the background model receives.
type Candidate struct {
	ID   int    `json:"id"`
	Text string `json:"text"`
}

type Pair struct {
	Keep int `json:"keep"`
	Drop int `json:"drop"`
}

type note struct {
	Candidate
	date, scope, until string
}

func candidates(content string) []note {
	var notes []note
	for i, line := range lines(content) {
		if IsRule(line) || strings.TrimSpace(line) == "" {
			continue
		}
		n := note{ID: i + 1, Text: line}
		parts := strings.SplitN(line, " · ", 3)
		if len(parts) == 3 && strings.HasPrefix(line, "- ") {
			date := strings.TrimPrefix(parts[0], "- ")
			if _, err := time.Parse(time.DateOnly, date); err == nil {
				n.date, n.scope, n.Text = date, parts[1], parts[2]
				if body, until, ok := strings.CutLast(n.Text, " · until "); ok {
					if _, err := time.Parse(time.DateOnly, until); err == nil {
						n.Text, n.until = body, until
					}
				}
			}
		}
		notes = append(notes, n)
	}
	return notes
}

// Keep unmatched quote marks case-sensitive too, including apostrophes in names.
var quotedValue = regexp.MustCompile("\x60[^\x60]*\x60|" + `"[^"]*"|“[^”]*”|'[^']*'|‘[^’]*’|[\x60"'“”‘’]`)

func normalized(text string) string {
	value := norm.NFC.String(strings.Join(strings.Fields(text), " "))
	// Case can distinguish paths, addresses and quoted values.
	if strings.ContainsAny(value, "/@\\:") || quotedValue.MatchString(value) {
		return value
	}
	return strings.ToLower(strings.TrimSuffix(value, "."))
}

type mergePlan struct {
	live  map[int]note
	drops map[int]int
}

func equalNotes(notes []note) mergePlan {
	p := mergePlan{live: make(map[int]note), drops: make(map[int]int)}
	type identity struct{ scope, until, text string }
	newest := make(map[identity]note)
	for _, n := range notes {
		key := identity{n.scope, n.until, normalized(n.Text)}
		if prev, ok := newest[key]; !ok || n.date >= prev.date {
			newest[key] = n
		}
	}
	for _, n := range notes {
		keep := newest[identity{n.scope, n.until, normalized(n.Text)}]
		if keep.ID != n.ID && len(p.drops) < maxJoins {
			p.drops[n.ID] = keep.ID
		} else {
			p.live[n.ID] = n
		}
	}
	return p
}

func (p mergePlan) inputs() []Candidate {
	result := make([]Candidate, 0, len(p.live))
	for _, n := range p.live {
		if redact.String(n.Text) == n.Text {
			result = append(result, n.Candidate)
		}
	}
	slices.SortFunc(result, func(a, b Candidate) int { return a.ID - b.ID })
	return result
}

func (p mergePlan) accept(pairs []Pair) {
	// Do not chain proposals: each proposed ID can participate only once.
	survivors := map[int]bool{}
	for _, id := range p.drops {
		survivors[id] = true
	}
	for _, pair := range pairs {
		if len(p.drops) >= maxJoins {
			break
		}
		keep, k := p.live[pair.Keep]
		drop, d := p.live[pair.Drop]
		if !k || !d || pair.Keep == pair.Drop || survivors[pair.Drop] || survivors[pair.Keep] ||
			keep.scope != drop.scope || keep.until != drop.until || !preservesFacts(keep.Text, drop.Text) {
			continue
		}
		p.drops[pair.Drop] = pair.Keep
		survivors[pair.Keep] = true
		delete(p.live, pair.Drop)
	}
}

// Preserve case, punctuation inside identifiers, and the order of words in a name or address.
var factTokens = regexp.MustCompile(
	quotedValue.String() + `|[+-]?[\pL\pM\pN]+(?:[.,/:@_'’+%#-]+[\pL\pM\pN]+)*[%]?|[^\s.,!?;:]`,
)

func qualifiers(text string) []string {
	var out []string
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && r != '\'' && r != '’'
	})
	for _, word := range words {
		word = strings.ReplaceAll(word, "’", "'")
		switch word {
		case "if",
			"only",
			"unless",
			"except",
			"when",
			"until",
			"se",
			"só",
			"somente",
			"apenas",
			"exceto",
			"quando",
			"até",
			"menos",
			"no",
			"not",
			"never",
			"none",
			"nor",
			"neither",
			"without",
			"nothing",
			"nobody",
			"nowhere",
			"cannot",
			"não",
			"nao",
			"nunca",
			"jamais",
			"nem",
			"sem",
			"nenhum",
			"nenhuma",
			"nenhuns",
			"nenhumas",
			"ninguém",
			"ninguem",
			"nada":
			out = append(out, word)
		default:
			if strings.HasSuffix(word, "n't") {
				out = append(out, word)
			}
		}
	}
	return out
}

func preservesFacts(keep, drop string) bool {
	if !slices.Equal(qualifiers(keep), qualifiers(drop)) || redact.String(keep) != keep || redact.String(drop) != drop {
		return false
	}
	// Accept a more specific wording only if it contains the entire fact at token boundaries.
	a, b := factTokens.FindAllString(keep, -1), factTokens.FindAllString(drop, -1)
	if len(b) == 0 {
		return false
	}
	for i := 0; i+len(b) <= len(a); i++ {
		if slices.Equal(a[i:i+len(b)], b) {
			return true
		}
	}
	return false
}
