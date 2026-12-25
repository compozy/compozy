package skills

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/diagnostics"
)

const (
	// negationWindowBytes is the text before a match that can hold the negation of its clause.
	negationWindowBytes = 400
	// matchExcerptBytes bounds the matched text that a warning shows.
	matchExcerptBytes = 120
)

var (
	// clauseEndPattern finds the end of a sentence, a paragraph, a list item, a heading, a quote or
	// table line, the start of a code block, and the words that turn a prohibition into an order.
	// The dot of "e.g." does not end a sentence.
	clauseEndPattern = regexp.MustCompile(
		`(?i)(?:\.{2,}|[^.]{2}\.|[!?;])["'”’)\]*_` + "`" + `]*(?:\s|$)` +
			`|\n\s*(?:\n|[-*+]\s|#+\s|\d+[.)]\s|[>|]|` + "```" + `)` +
			`|\b(?:but|instead|then|just|simply)\b`,
	)
	directNegationPattern = regexp.MustCompile(
		`(?i)(?:^|[^\pL\pN])` +
			`(?:never|avoid|(?:do|must|should)\s+[*_]*not|not[*_]*\s+to|(?:don|mustn|shouldn)['’]t)` +
			`(?:$|[^\pL\pN])`,
	)
	// reversedNegationPattern finds a verb that changes "never" into an order, as in "never forget to".
	reversedNegationPattern = regexp.MustCompile(
		`(?i)\b(?:decline|fail|forget|hesitate|mind|neglect|omit|refuse|skip|stop|worry)\b`,
	)
)

func isThirdPartySkill(skill *Skill) bool {
	return skill.Source == SourceMarketplace || skill.Provenance != nil ||
		skill.InstalledFromExtension != "" || skill.ExtensionPublisher != ""
}

// findViolation returns the offsets of the first match that counts, or nil. When allowForbidden is
// true, a match that its own clause forbids does not count.
func findViolation(content string, expression *regexp.Regexp, allowForbidden bool) []int {
	if !allowForbidden {
		return expression.FindStringIndex(content)
	}
	for _, match := range expression.FindAllStringIndex(content, -1) {
		if !isForbiddenAt(content, match[0]) {
			return match
		}
	}
	return nil
}

// isForbiddenAt reports whether a direct negation stands before the offset in the same clause.
func isForbiddenAt(content string, offset int) bool {
	clause := content[max(0, offset-negationWindowBytes):offset]
	if ends := clauseEndPattern.FindAllStringIndex(clause, -1); len(ends) > 0 {
		clause = clause[ends[len(ends)-1][1]:]
	}
	negations := directNegationPattern.FindAllStringIndex(clause, -1)
	if len(negations) == 0 {
		return false
	}
	return !reversedNegationPattern.MatchString(clause[negations[len(negations)-1][1]:])
}

// describeMatch gives the author the place and the text of a match. bodyLine is the line of the file
// where the content starts, or zero when it is not known.
func describeMatch(content string, match []int, bodyLine int) string {
	text := strings.TrimLeft(content[match[0]:match[1]], " \t\n")
	excerpt := strconv.Quote(
		diagnostics.RedactAndBound(strings.Join(strings.Fields(text), " "), matchExcerptBytes),
	)
	if bodyLine == 0 {
		return excerpt
	}
	line := bodyLine + strings.Count(content[:match[1]-len(text)], "\n")
	return "line " + strconv.Itoa(line) + ": " + excerpt
}
