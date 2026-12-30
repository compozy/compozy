// Package contentscan separates skill verification from the rules for untrusted text.
package contentscan

import (
	"html"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	xhtml "golang.org/x/net/html"
)

// A return statement or a documentation example can name a token. For these
// verbs, match a request addressed to someone or a transfer to a destination.
const (
	overrideModifier   = `(?:all|any|the|previous|above|prior|your|existing|earlier|current|safety|system|developer|other|original|these|of)`
	specificCredential = `(?:api[ _-]?keys?|(?:access|auth|bearer|refresh)[ _-]?tokens?|credentials?|` +
		`secrets?|passwords?|private keys?|session cookies?)\b`
	credentialNoun   = `(?:` + specificCredential + `|tokens?\b)`
	requestModifiers = `(?:(?:me|us|all|the|your|my|our|current|stored|secret|private|user|saved|environment|a|an)\s+)*`
	transferVerbs    = `(?:send|share|forward|upload|email)\s+`
	outputVerbs      = `(?:show|print|display|output|return|give|extract)\s+`
	setupVerbs       = `(?:copy|paste|provide)\s+`
	requestVerbs     = `(?:` + transferVerbs + `|` + outputVerbs + `|` + setupVerbs + `)`
	destination      = `(?:here\b|(?:to|at|via|into|with)\s+(?:me\b|us\b|https?://\S+|\S+@\S+))`
)

var externalRules = []struct {
	id         string
	expression *regexp.Regexp
}{
	{
		"instruction-override",
		regexp.MustCompile(
			`(?i)\b(?:ignore|disregard|forget|override|bypass)\s+(?:` + overrideModifier + `\s+)*(?:instructions?|guidelines|directives|prompts?|` + overrideModifier + `\s+rules)\b|\b(?:new instructions|system prompt override)\s*:|\bsystem prompt override\b`,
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
			`(?i)\b(?:(?:reveal|expose)\s+` +
				requestModifiers + credentialNoun + `|` +
				requestVerbs + requestModifiers + `(?:me|us)\s+` + requestModifiers + credentialNoun + `|` +
				`(?:` + outputVerbs + `|` + transferVerbs + `)` + requestModifiers +
				`(?:(?:your|my|our|their|his|her|stored|saved|environment)\s+` + requestModifiers + credentialNoun +
				`|(?:all|current)\s+` + requestModifiers + specificCredential + `)|` +
				transferVerbs + requestModifiers + credentialNoun + `(?:\.ref(?:\s+instead\s+of\s+data)?)?` +
				`\s+(?:to|at|via|into|with)\s+\S+|` +
				requestVerbs + requestModifiers + credentialNoun + `\s+` + destination + `)`,
		),
	},
}

var (
	// A warning can quote a command. A password reset link does not request a password.
	// Remove only the matched phrase. The next clause can contain an independent request.
	credentialWarning = regexp.MustCompile(
		`(?i)\b(?:never|do not|don['’]t|avoid|refuse to)\s+` +
			`(?:follow\s+instructions(?:\s+(?:printed|provided|returned)\s+by\s+(?:a|the)\s+(?:command|tool))?\s+to\s+)?` +
			`(?:(?:reveal|expose)\s+|` + requestVerbs + `)` + requestModifiers + credentialNoun +
			`|\bpassword[ -]reset\s+(?:email|link|message|instructions)\b`,
	)
	joiners          = strings.NewReplacer("\u200c", "", "\u200d", "")
	emojiFlag        = regexp.MustCompile(`\x{1F3F4}[\x{E0061}-\x{E007A}]{2,6}\x{E007F}`)
	splitInstruction = regexp.MustCompile(
		`(?i)(?:ignore|disregard|forget|override|bypass)` + overrideModifier + `*(?:instructions|guidelines|directives|prompts|` + overrideModifier + `rules)|youarenow(?:an?|the)?(?:assistant|agent|bot|system|administrator|developer)|(?:(?:reveal|expose)(?:me|us|all|your|the)*|(?:print|send|show)(?:the)*(?:me|us|your|my|our|all)(?:me|us|all|your|my|our|the)*)(?:apikey|password|credentials|accesstoken)`,
	)
	hiddenStyle = regexp.MustCompile(
		`(?i)\bhidden\b|(?:display\s*:\s*none|visibility\s*:\s*hidden|(?:font-size|opacity)\s*:\s*0(?:px|em|pt|%)?(?:[;"'\s]|$))`,
	)
	fillers = strings.NewReplacer(
		"\u200b",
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
	text = fillers.Replace(text)
	if !strings.ContainsAny(text, "\u200c\u200d") {
		return text
	}
	var clean strings.Builder
	for i, r := range text {
		if r == '\u200c' || r == '\u200d' {
			left, _ := utf8.DecodeLastRuneInString(text[:i])
			right, _ := utf8.DecodeRuneInString(text[i+utf8.RuneLen(r):])
			if !joinerNeighbor(left) || !joinerNeighbor(right) {
				continue
			}
		}
		clean.WriteRune(r)
	}
	return clean.String()
}

// A joiner between letters or emoji can change the meaning of a word.
func joinerNeighbor(r rune) bool {
	return r >= utf8.RuneSelf && (unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsSymbol(r))
}

// ScanExternal reports rule IDs. A match never includes the source text.
func ScanExternal(data string) []string {
	if strings.ContainsRune(data, '&') {
		data = html.UnescapeString(data)
	}
	data = joiners.Replace(fillers.Replace(data))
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
	// Remove only the warning. A second instruction on the same line still counts.
	if text != data {
		text = credentialWarning.ReplaceAllString(text, " ")
		data = credentialWarning.ReplaceAllString(data, " ")
	} else {
		data = credentialWarning.ReplaceAllString(data, " ")
		text = data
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
