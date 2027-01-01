package redact

import (
	"regexp"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// sensitiveAssignmentStemPattern is the mandatory part of sensitiveAssignmentKeyPattern.
var sensitiveAssignmentStemPattern = regexp.MustCompile(`(?i)(?:` + sensitiveAssignmentStems + `)`)

// The assignment expressions are case-insensitive, so these two runes also match "s" and "k".
const (
	foldedLowerS = "\u017f"
	foldedLowerK = "\u212a"
)

// replaceAssignments equals assignmentPattern.ReplaceAllStringFunc(value, redactAssignment).
// It runs the expression only where a sensitive key is followed by a separator and a value.
func replaceAssignments(value string) string {
	return replaceAtCandidates(value, assignmentPattern, nextAssignmentCandidate, redactAssignment)
}

// replaceQuotedAssignments equals
// quotedAssignmentPattern.ReplaceAllStringFunc(value, redactQuotedAssignment).
func replaceQuotedAssignments(value string) string {
	return replaceAtCandidates(value, quotedAssignmentPattern, nextQuotedAssignmentCandidate, redactQuotedAssignment)
}

// replaceAtCandidates replaces every leftmost match of expression. next returns the first offset at
// or after from where a match can start, or -1. An expression that scans a large tool payload byte
// by byte dominates transcript projection, while the separators that a match needs are cheap to find.
func replaceAtCandidates(
	value string,
	expression *regexp.Regexp,
	next func(value string, from int) int,
	replace func(string) string,
) string {
	if strings.Contains(value, foldedLowerS) || strings.Contains(value, foldedLowerK) {
		return expression.ReplaceAllStringFunc(value, replace)
	}
	var out strings.Builder
	copied := 0
	for {
		start := next(value, copied)
		if start < 0 {
			break
		}
		// The byte before start is never a word character, so \b holds the same way in the suffix.
		match := expression.FindStringIndex(value[start:])
		if match == nil {
			break
		}
		matchStart, matchEnd := start+match[0], start+match[1]
		out.WriteString(value[copied:matchStart])
		out.WriteString(replace(value[matchStart:matchEnd]))
		copied = matchEnd
	}
	if copied == 0 {
		return value
	}
	out.WriteString(value[copied:])
	return out.String()
}

// nextAssignmentCandidate finds `key : value` or `key = value` and returns the start of the key.
func nextAssignmentCandidate(value string, from int) int {
	for i := from; i < len(value); i++ {
		if value[i] != ':' && value[i] != '=' {
			continue
		}
		valueStart := skipRegexpSpace(value, i+1)
		if valueStart == len(value) || value[valueStart] == ',' || value[valueStart] == ';' {
			continue
		}
		keyEnd := trimRegexpSpaceBefore(value, from, i)
		keyStart := assignmentKeyStart(value, from, keyEnd)
		if isSensitiveAssignmentKey(value[keyStart:keyEnd]) {
			return keyStart
		}
	}
	return -1
}

// nextQuotedAssignmentCandidate finds `"key" : "` and returns the offset of the opening quote.
func nextQuotedAssignmentCandidate(value string, from int) int {
	for i := from; i < len(value); i++ {
		if value[i] != ':' {
			continue
		}
		valueStart := skipRegexpSpace(value, i+1)
		if valueStart == len(value) || !isQuote(value[valueStart]) {
			continue
		}
		closing := trimRegexpSpaceBefore(value, from, i) - 1
		if closing < from || !isQuote(value[closing]) {
			continue
		}
		keyStart := assignmentKeyStart(value, from, closing)
		if keyStart > from && isQuote(value[keyStart-1]) && isSensitiveAssignmentKey(value[keyStart:closing]) {
			return keyStart - 1
		}
	}
	return -1
}

func isSensitiveAssignmentKey(key string) bool {
	return containsSensitiveAssignmentStem(key) && sensitiveAssignmentStemPattern.MatchString(key)
}

func assignmentKeyStart(value string, from, end int) int {
	for end > from && isAssignmentKeyByte(value[end-1]) {
		end--
	}
	return end
}

func isAssignmentKeyByte(c byte) bool {
	return isASCIIAlphaNum(c) || c == '_' || c == '.' || c == '-'
}

func isQuote(c byte) bool {
	return c == '"' || c == '\''
}

// isRegexpSpace matches the bytes of \s in Go regular expressions.
func isRegexpSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\f' || c == '\r'
}

func skipRegexpSpace(value string, from int) int {
	for from < len(value) && isRegexpSpace(value[from]) {
		from++
	}
	return from
}

func trimRegexpSpaceBefore(value string, from, end int) int {
	for end > from && isRegexpSpace(value[end-1]) {
		end--
	}
	return end
}

func isSensitiveFlag(arg string) bool {
	flag, ok := strings.CutPrefix(arg, "--")
	return ok && !strings.ContainsAny(flag, "= \t\r\n") && IsSensitiveKey(flag)
}

func isShellCommandFlag(arg string) bool {
	flags, ok := strings.CutPrefix(arg, "-")
	return ok && !strings.HasPrefix(flags, "-") && strings.Contains(flags, "c")
}

// Shell words can join escaped, quoted and literal fragments in one value.
// Parse the source without expanding it, then keep the following commands intact.
func maskShellSecrets(script string) string {
	file, err := syntax.NewParser().Parse(strings.NewReader(script), "")
	if err != nil {
		return Marker
	}
	var out strings.Builder
	copied := 0
	values := make(map[*syntax.Word]bool)
	syntax.Walk(file, func(node syntax.Node) bool {
		var flagValue bool
		switch n := node.(type) {
		case *syntax.CallExpr:
			markSensitiveValues(n.Args, values)
			return true
		case *syntax.Word:
			flagValue = values[n]
		case *syntax.Assign:
		default:
			return true
		}
		start, end := int(node.Pos().Offset()), int(node.End().Offset())
		if start < copied || end > len(script) || end <= start {
			return true
		}
		if !flagValue {
			key, _, ok := strings.Cut(script[start:end], "=")
			if !ok || assignmentKeyStart(key, 0, len(key)) != 0 || !IsSensitiveKey(key) {
				return true
			}
			start += len(key) + 1
		}
		out.WriteString(script[copied:start])
		out.WriteString(Marker)
		copied = end
		return false
	})
	if copied == 0 {
		return script
	}
	out.WriteString(script[copied:])
	return out.String()
}

// Flag values belong to one command, even when the script contains nested calls.
func markSensitiveValues(args []*syntax.Word, values map[*syntax.Word]bool) {
	sensitive := false
	for _, word := range args {
		if sensitive {
			values[word] = true
			sensitive = false
			continue
		}
		sensitive = isSensitiveFlag(word.Lit())
	}
}
