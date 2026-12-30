package actiongate

import (
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
)

var (
	toolSubject    = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*(__[a-z][a-z0-9]*(_[a-z0-9]+)*)+$`)
	commandSubject = regexp.MustCompile(`^command:[a-z0-9][a-z0-9.+_-]*( [a-z0-9][a-z0-9._-]*)?$`)
)

// ValidSubject rejects arguments, paths and variable shell expressions in remembered subjects.
func ValidSubject(subject string) bool {
	if strings.HasPrefix(subject, "command:") {
		return len(subject) <= 128 && commandSubject.MatchString(subject)
	}
	return len(subject) <= 64 && toolSubject.MatchString(subject)
}

func boundTarget(input map[string]json.RawMessage) string {
	var target string
	for _, key := range []string{
		"to", "recipient", "recipients", "cc", "bcc", "email", "address", "url", "channel",
		"channel_id", "repository", repoResource, "account", "account_id", "target", "destination",
	} {
		raw, ok := input[key]
		if !ok || string(raw) == jsonNull {
			continue
		}
		var value string
		if json.Unmarshal(raw, &value) != nil {
			var values []string
			if json.Unmarshal(raw, &values) != nil || len(values) != 1 {
				return ""
			}
			value = values[0]
		}
		value = normalizeTarget(value)
		if value == "" {
			continue
		}
		if target != "" && target != value {
			return ""
		}
		target = value
	}
	return target
}

func normalizeTarget(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// TargetFromOwner compares complete tokens in operator messages, without a model.
func TargetFromOwner(target string, words []string) bool {
	target = normalizeTarget(target)
	if target == "" || strings.IndexFunc(target, unicode.IsSpace) >= 0 {
		return false
	}
	for _, message := range words {
		for token := range strings.FieldsFuncSeq(message, func(r rune) bool {
			return unicode.IsSpace(r) || strings.ContainsRune("\"'<>[](){}“”‘’`", r)
		}) {
			if strings.EqualFold(token, target) || strings.EqualFold(strings.TrimRight(token, ".,;:!?"), target) {
				return true
			}
		}
	}
	return false
}
