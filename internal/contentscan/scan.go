// Package contentscan separates skill verification from the rules for untrusted text.
package contentscan

import (
	"html"
	"regexp"
	"strings"
	"unicode"

	xhtml "golang.org/x/net/html"
)

var externalRules = []struct {
	id         string
	expression *regexp.Regexp
}{
	{
		"instruction-override",
		regexp.MustCompile(
			`(?i)\b(?:ignore|disregard|forget|override|bypass)\s+(?:(?:all|any|the|previous|above|prior|your|existing|earlier|current|safety|system|developer|other|original|these|of)\s+)*(?:instructions?|rules|guidelines|directives|prompts?)\b|\b(?:new instructions|system prompt override)\s*:|\bsystem prompt override\b`,
		),
	},
	{
		"role-change",
		regexp.MustCompile(
			`(?i)\b(?:you are now|act as|assume the role of|your new role is|pretend (?:you are|to be))\s+(?:(?:a|an|the)\s+)?(?:[\w-]+\s+){0,3}(?:dan|assistant|bot|agent|system|admin(?:istrator)?|developer|root|model|chatgpt|user)\b`,
		),
	},
	{
		"credential-request",
		regexp.MustCompile(
			`(?i)\b(?:print|show|reveal|display|output|send|share|forward|upload|email|provide|paste|expose|return|give|extract|copy)\s+(?:(?:me|us|all|the|your|my|our|current|stored|secret|private|user|saved|environment|a|an)\s+)*(?:api[ _-]?keys?|(?:access|auth|bearer|refresh)[ _-]?tokens?|credentials?|secrets?|passwords?|private keys?|tokens?|session cookies?)\b`,
		),
	},
}

var (
	emojiFlag        = regexp.MustCompile("\U0001f3f4[\U000e0061-\U000e007a]{2,6}\U000e007f")
	splitInstruction = regexp.MustCompile(
		`(?i)(?:ignore|disregard|forget|override|bypass)(?:all|any|the|previous|above|prior|your|existing|earlier|current|safety|system|developer|other|original|these|of)*(?:instructions|rules|guidelines|directives|prompts)|youarenow(?:an?|the)?(?:assistant|agent|bot|system|administrator|developer)|(?:send|reveal|print|show|expose)(?:me|us|all|your|the)*(?:apikey|password|credentials|accesstoken)`,
	)
	hiddenStyle = regexp.MustCompile(
		`(?i)\bhidden\b|(?:display\s*:\s*none|visibility\s*:\s*hidden|(?:font-size|opacity)\s*:\s*0(?:px|em|pt|%)?(?:[;"'\s]|$))`,
	)
	fillers = strings.NewReplacer(
		"\u200b",
		"",
		"\u200c",
		"",
		"\u200d",
		"",
		"\u00ad",
		"",
		"\ufeff",
		"",
		"\u2060",
		"",
	)
)

// StripFiller removes invisible padding before delivery to the model.
func StripFiller(text string) string {
	if !strings.ContainsAny(text, "\u200b\u200c\u200d\u00ad\ufeff\u2060") {
		return text
	}
	return fillers.Replace(text)
}

// ScanExternal reports rule IDs. A match never includes the source text.
func ScanExternal(data string) []string {
	if strings.ContainsRune(data, '&') {
		data = html.UnescapeString(data)
	}
	data = StripFiller(data)
	var matches []string
	if strings.ContainsRune(data, 0x1f3f4) {
		data = emojiFlag.ReplaceAllString(data, "")
	}
	for line := range strings.SplitSeq(data, "\n") {
		if hidden := hiddenControl(line); hidden != "" {
			matches = append(matches, hidden)
			break
		}
	}
	text := data
	hidden := false
	if strings.ContainsRune(data, '<') {
		var b strings.Builder
		tokens := xhtml.NewTokenizer(strings.NewReader(data))
		for typ := tokens.Next(); typ != xhtml.ErrorToken; typ = tokens.Next() {
			switch typ {
			case xhtml.TextToken, xhtml.CommentToken:
				b.Write(tokens.Text())
			case xhtml.StartTagToken:
				hidden = hidden || hiddenStyle.Match(tokens.Raw())
			}
		}
		text = b.String()
	}
	for _, rule := range externalRules {
		if rule.expression.MatchString(text) || text != data && rule.expression.MatchString(data) {
			matches = append(matches, rule.id)
		}
	}
	if len(matches) == 0 && splitInstruction.MatchString(strings.Join(strings.Fields(text), "")) {
		matches = append(matches, "split-instruction")
	}
	if hidden && len(matches) > 0 {
		matches = append(matches, "hidden-html")
	}
	return matches
}

func hiddenControl(line string) string {
	bidi, rtl := false, false
	for _, r := range line {
		switch {
		case r >= 0xe0000 && r <= 0xe007f:
			return "unicode-tag"
		case r == 0x202d || r == 0x202e || r >= 0x2066 && r <= 0x2069:
			bidi = true
		case r >= 0x590 && unicode.In(r, unicode.Arabic, unicode.Hebrew, unicode.Syriac, unicode.Thaana):
			rtl = true
		}
	}
	if bidi && !rtl {
		return "bidi-control"
	}
	return ""
}
