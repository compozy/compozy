package acp

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

func pairAgyElicitationCompanion(
	question *elicitationQuestion,
	properties map[string]any,
	required map[string]struct{},
	consumed map[string]struct{},
) {
	if _, ok := agyQuestionNumber(question.key); !ok {
		return
	}
	custom := question.key + "_other"
	if _, requiredParent := required[question.key]; requiredParent {
		return
	}
	if _, requiredCustom := required[custom]; requiredCustom {
		return
	}
	companion, ok := properties[custom].(map[string]any)
	if !ok || !isPlainStringProperty(companion) || elicitationStringField(companion, "title") != "Other" {
		return
	}
	question.customKey = custom
	consumed[custom] = struct{}{}
}

func agyQuestionNumber(key string) (uint64, bool) {
	digits, ok := strings.CutPrefix(key, "q")
	if !ok || digits == "" {
		return 0, false
	}
	for _, digit := range digits {
		if digit < '0' || digit > '9' {
			return 0, false
		}
	}
	number, err := strconv.ParseUint(digits, 10, 64)
	return number, err == nil
}

func sortAgyElicitationQuestions(questions []elicitationQuestion) {
	for _, question := range questions {
		if _, ok := agyQuestionNumber(question.key); !ok {
			return
		}
	}
	slices.SortStableFunc(questions, func(a, b elicitationQuestion) int {
		left, _ := agyQuestionNumber(a.key)
		right, _ := agyQuestionNumber(b.key)
		return cmp.Compare(left, right)
	})
}
