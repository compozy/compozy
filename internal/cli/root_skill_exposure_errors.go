package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/skills"
)

func renderSkillExposureExecutionError(err error) (string, bool) {
	payload, ok := skillExposureErrorPayload(err)
	if !ok {
		return "", false
	}
	failures := 0
	for _, result := range payload.Results {
		if !result.OK && (result.Error == nil ||
			(result.Error.Code != skills.ExposureCodeRolledBack && result.Error.Code != skills.ExposureCodeNotApplied)) {
			failures++
		}
	}
	count := skillExposureFailureCount(failures, len(payload.Results))
	if payload.RolledBack != nil && *payload.RolledBack {
		count += humanLabel("; completed targets rolled back")
	}
	title := fmt.Sprintf(humanLabel("Error: skill exposure failed (%s)"), count)
	if createdErr, created := errors.AsType[*skillCreatedExposureError](err); created && createdErr != nil {
		title += humanLabel(" — the skill was created; fix the cause and run `compozy skill expose`")
	}
	lines := []string{title}
	for _, result := range payload.Results {
		if result.OK || result.Error == nil {
			continue
		}
		detail := exposureFailureDetail(*result.Error)
		line := "  " + result.Target + "  " + result.Error.Code
		if detail != "" {
			line += " — " + detail
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n"), true
}

func skillExposureFailureCount(failures, total int) string {
	if total > 1 {
		return fmt.Sprintf(humanLabel("%s of %s targets"), OutputHuman.count(failures), OutputHuman.count(total))
	}
	if failures == 1 {
		return humanLabel("1 target")
	}
	return fmt.Sprintf(humanLabel("%s targets"), OutputHuman.count(failures))
}

func exposureFailureDetail(payload contract.SkillExposureErrorPayload) string {
	if payload.OccupiedBy != "" {
		return humanLabel("occupied by ") + payload.OccupiedBy
	}
	message := strings.TrimSpace(payload.Message)
	if !usePortuguese() {
		return message
	}
	if rest, ok := strings.CutPrefix(message, "expose target "); ok {
		if quoted, err := strconv.QuotedPrefix(rest); err == nil {
			if enabled, found := strings.CutPrefix(rest[len(quoted):], " is disabled; enabled targets: "); found {
				return fmt.Sprintf(humanLabel("expose target %s is disabled; enabled targets: %s"), quoted, enabled)
			}
		}
	}
	return humanSkillDiagnostic(message)
}

// The skill API sends quoted names and paths in the message. Only translate
// complete catalog entries and retain the original quoting of each argument.
func humanSkillDiagnostic(message string) string {
	if !usePortuguese() {
		return message
	}
	var pattern strings.Builder
	var values []any
	rest := message
	for {
		index := strings.IndexByte(rest, '"')
		if index < 0 {
			break
		}
		if len(values) == 2 || strings.Contains(rest[:index], "%") {
			return message
		}
		quoted, err := strconv.QuotedPrefix(rest[index:])
		if err != nil {
			return message
		}
		pattern.WriteString(rest[:index])
		pattern.WriteString("%s")
		values = append(values, quoted)
		rest = rest[index+len(quoted):]
	}
	if strings.Contains(rest, "%") {
		return message
	}
	pattern.WriteString(rest)
	if label, ok := portugueseOutput()["skill_error."+pattern.String()]; ok {
		return fmt.Sprintf(label, values...)
	}
	return message
}

func marshalSkillExposureExecutionError(args []string, err error) ([]byte, bool) {
	payload, ok := skillExposureErrorPayload(err)
	if !ok {
		return nil, false
	}
	return marshalStructuredPayload(args, payload)
}

func skillExposureErrorPayload(err error) (contract.SkillExposureFailureResponse, bool) {
	apiErr, ok := errors.AsType[interface {
		error
		skillExposureErrorPayload() contract.SkillExposureFailureResponse
	}](err)
	if !ok {
		return contract.SkillExposureFailureResponse{}, false
	}
	return apiErr.skillExposureErrorPayload(), true
}
