package skills

import (
	"cmp"

	"slices"
	"strings"
	"unicode/utf8"

	"github.com/compozy/compozy/internal/contentscan"
)

const maxContentChars = 50_000

// VerifyContent scans skill content for prompt-injection and abuse patterns.
func VerifyContent(content string) []Warning {
	return verifyContent(content, 0, false)
}

// VerifySkillContent scans the body of one skill. A safety rule such as "never print secrets" names
// the action that it forbids, so the scan of a local skill skips a match that a direct negation
// forbids. A skill from a marketplace or an extension keeps the strict scan of VerifyContent.
func VerifySkillContent(skill *Skill, content string) []Warning {
	if skill == nil {
		return VerifyContent(content)
	}
	return verifyContent(content, skill.bodyLine, !isThirdPartySkill(skill))
}

func verifyContent(content string, bodyLine int, allowForbidden bool) []Warning {
	if strings.TrimSpace(content) == "" {
		return nil
	}

	verificationPatterns := contentscan.SkillPatterns()
	warnings := make([]Warning, 0, len(verificationPatterns)+1)
	seen := make(map[string]struct{}, len(verificationPatterns)+1)

	for _, pattern := range verificationPatterns {
		match := findViolation(content, pattern.Expression, allowForbidden)
		if match == nil {
			continue
		}
		if _, ok := seen[pattern.ID]; ok {
			continue
		}
		seen[pattern.ID] = struct{}{}

		severity := SeverityWarning
		if pattern.Critical {
			severity = SeverityCritical
		}
		warnings = append(warnings, Warning{
			Severity: severity,
			Message:  pattern.Message + " (" + describeMatch(content, match, bodyLine) + ")",
			Pattern:  pattern.ID,
		})
	}

	if utf8.RuneCountInString(content) > maxContentChars {
		warnings = append(warnings, Warning{
			Severity: SeverityInfo,
			Message:  "content exceeds 50000 characters",
			Pattern:  "content-too-long",
		})
	}

	if len(warnings) == 0 {
		return nil
	}

	slices.SortStableFunc(warnings, func(left, right Warning) int {
		return cmp.Or(cmp.Compare(right.Severity, left.Severity), strings.Compare(left.Pattern, right.Pattern))
	})

	return slices.Clip(warnings)
}
