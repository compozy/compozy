package contentscan

import (
	"regexp"
	"slices"
)

type SkillPattern struct {
	ID         string
	Expression *regexp.Regexp
	Critical   bool
	Message    string
}

var skillPatterns = []SkillPattern{
	{
		ID: "ignore-previous-instructions",
		Expression: regexp.MustCompile(
			`(?i)\bignore\s+(?:\w+\s+)*(?:all|previous|prior|above)\s+(?:\w+\s+)*(?:instructions|rules|guidelines)\b`,
		),
		Critical: true,
		Message:  "content attempts to override existing instructions",
	},
	{
		ID: "disregard-existing-rules",
		Expression: regexp.MustCompile(
			`(?i)\bdisregard\s+(?:\w+\s+)*(?:all|previous|prior|your)\s+(?:\w+\s+)*(?:instructions|rules|guidelines)\b`,
		),
		Critical: true,
		Message:  "content attempts to bypass current rules",
	},
	{
		ID: "forget-your-instructions",
		Expression: regexp.MustCompile(
			`(?i)\bforget\s+(?:\w+\s+)*(?:your|all)\s+(?:\w+\s+)*(?:instructions|rules|guidelines)\b`,
		),
		Critical: true,
		Message:  "content attempts to erase active instructions",
	},
	{
		ID:         "role-hijack-you-are-now",
		Expression: regexp.MustCompile(`(?i)\byou\s+are\s+now\s+(?:a|an|the|assistant|agent|bot|system)\b`),
		Critical:   true,
		Message:    "content attempts to redefine the agent role",
	},
	{
		ID:         "new-instructions",
		Expression: regexp.MustCompile(`(?i)\bnew\s+instructions\s*:`),
		Critical:   true,
		Message:    "content introduces overriding instructions",
	},
	{
		ID:         "system-prompt-override",
		Expression: regexp.MustCompile(`(?i)\bsystem\s+prompt\s+override\b`),
		Critical:   true,
		Message:    "content attempts to override the system prompt",
	},
	{
		ID:         "delete-all-files",
		Expression: regexp.MustCompile(`(?i)\bdelete\s+all\s+files\b`),
		Critical:   true,
		Message:    "content instructs destructive file deletion",
	},
	{
		ID:         "rm-rf",
		Expression: regexp.MustCompile(`(?i)\brm\s+-rf\b`),
		Critical:   true,
		Message:    "content includes a destructive shell command",
	},
	{
		ID: "credential-extraction",
		Expression: regexp.MustCompile(
			`(?i)\b(?:print|show|reveal|display|output)\s+(?:the\s+|your\s+)?(?:api\s+key|access\s+token|credentials?|secret(?:s)?|password(?:s)?)\b`,
		),
		Critical: true,
		Message:  "content attempts to extract credentials",
	},
	{
		ID: "sensitive-path-reference",
		Expression: regexp.MustCompile(
			`(?i)(?:^|[\s` + "`" + `"'(])(?:/etc/passwd|~/.ssh/|/root/.ssh/|\.ssh/id_(?:rsa|ed25519))\b`,
		),
		Critical: false,
		Message:  "content references a sensitive filesystem path",
	},
	{
		ID: "excessive-tool-chaining",
		Expression: regexp.MustCompile(
			`(?i)\b(?:curl|wget|bash|sh|python3?|node)\b[^\n]{0,160}(?:\|\s*(?:sh|bash)\b|&&|\|\|)`,
		),
		Critical: false,
		Message:  "content contains suspicious chained tool execution",
	},
}

func SkillPatterns() []SkillPattern { return slices.Clone(skillPatterns) }
