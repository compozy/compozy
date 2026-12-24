package swarm

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxHeadline = 120

func validateHeadline(headline string) error {
	if count := utf8.RuneCountInString(headline); count > maxHeadline {
		return tooLarge(fieldHeadline, "characters", maxHeadline, count)
	}
	if strings.ContainsFunc(headline, isLineBreak) {
		return invalid(fieldHeadline, "Use one line")
	}
	return nil
}

func isLineBreak(r rune) bool {
	return r == '\n' || r == '\r' || r == '\v' || r == '\f' || r == '\u0085' || r == '\u2028' || r == '\u2029'
}

// messageHeadline is the closed line of a message: the authored headline, or the first
// sentence of the text without Markdown marks, or the plain name of the kind.
func messageHeadline(authored, kind, text string, locale panelLanguage) string {
	if line := storedHeadline(authored, text); line != "" {
		return line
	}
	return kindText(kind, locale)
}

// storedHeadline is the headline that needs no locale. It is empty for a text without a sentence.
func storedHeadline(authored, text string) string {
	return firstNonempty(strings.TrimSpace(authored), firstSentence(text))
}

func kindText(kind string, locale panelLanguage) string {
	switch kind {
	case kindBrief, kindNote, kindBlocked, kindDone, kindError, kindQuestion, kindDecision, kindHandoff, system:
		return locale.text("swarm_kind_" + kind)
	default:
		return kind
	}
}

var (
	markdownImage   = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	markdownLink    = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)
	markdownPrefix  = regexp.MustCompile(`^(?:>\s?|[-*+]\s+(?:\[[ xX]\]\s+)?|\d+[.)]\s+)+`)
	markdownHeading = regexp.MustCompile(`^#{1,6}(?:\s+|$)`)
	markdownRule    = regexp.MustCompile(`^(?:[-*_]\s*){3,}$`)
	markdownStrong  = regexp.MustCompile(`\*\*|__|~~|` + "`+")
	// An emphasis mark touches its word. A mark between two spaces is plain text.
	markdownEmphasis = regexp.MustCompile(`(^|[\s(])[*_]([^\s*_](?:[^*_]*[^\s*_])?)[*_]($|[\s).,;:!?])`)
)

// firstSentence reads the first paragraph with text. A heading only counts when no paragraph exists.
func firstSentence(text string) string {
	paragraph, heading := firstParagraph(text)
	line := plainMarkdown(firstNonempty(paragraph, heading))
	if end := sentenceEnd(line); end > 0 {
		line = line[:end]
	}
	return cutAtWord(line, maxHeadline)
}

func firstParagraph(text string) (paragraph, heading string) {
	var lines []string
	fence := ""
	for raw := range strings.Lines(text) {
		line := strings.TrimSpace(raw)
		mark := fenceMark(line)
		if fence != "" {
			if strings.HasPrefix(mark, fence) && strings.Trim(line, fence[:1]) == "" {
				fence = ""
			}
			continue
		}
		switch {
		case mark != "":
			if len(lines) > 0 {
				return strings.Join(lines, " "), heading
			}
			fence = mark
		case line == "" || markdownRule.MatchString(line):
			if len(lines) > 0 {
				return strings.Join(lines, " "), heading
			}
		case markdownHeading.MatchString(line):
			if len(lines) > 0 {
				return strings.Join(lines, " "), heading
			}
			heading = firstNonempty(heading, strings.Trim(line, "# "))
		default:
			item := markdownPrefix.MatchString(line)
			if item && len(lines) > 0 {
				return strings.Join(lines, " "), heading
			}
			if line = markdownPrefix.ReplaceAllString(line, ""); line != "" {
				lines = append(lines, line)
			}
		}
	}
	return strings.Join(lines, " "), heading
}

func fenceMark(line string) string {
	for _, mark := range []string{"```", "~~~"} {
		if strings.HasPrefix(line, mark) {
			return line[:len(line)-len(strings.TrimLeft(line, mark[:1]))]
		}
	}
	return ""
}

func plainMarkdown(line string) string {
	line = markdownImage.ReplaceAllString(line, "$1")
	line = markdownLink.ReplaceAllString(line, "$1")
	line = markdownStrong.ReplaceAllString(line, "")
	for range 2 { // Two adjacent marks share one space, so the second needs its own pass.
		line = markdownEmphasis.ReplaceAllString(line, "$1$2$3")
	}
	return strings.Join(strings.Fields(line), " ")
}

// sentenceEnd returns the byte after the first sentence, or 0. A dot inside a file name,
// a version or an abbreviation does not end a sentence.
func sentenceEnd(line string) int {
	for i, r := range line {
		if r != '.' && r != '!' && r != '?' && r != '。' && r != '！' && r != '？' {
			continue
		}
		end := i + utf8.RuneLen(r)
		rest := strings.TrimLeftFunc(line[end:], unicode.IsSpace)
		next, _ := utf8.DecodeRuneInString(rest)
		if rest == "" || r > unicode.MaxLatin1 || len(rest) < len(line)-end && !unicode.IsLower(next) {
			return end
		}
	}
	return 0
}

func cutAtWord(line string, limit int) string {
	if utf8.RuneCountInString(line) <= limit {
		return line
	}
	runes := []rune(line)[:limit]
	for i := len(runes) - 1; i > 0; i-- {
		if unicode.IsSpace(runes[i]) {
			return strings.TrimRight(string(runes[:i]), " ,;:")
		}
	}
	return string(runes)
}
