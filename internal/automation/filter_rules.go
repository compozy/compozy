package automation

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/automation/model"
)

const (
	opNotContains = "not_contains"
	opNotEquals   = "not_equals"
)

type Precheck = model.Precheck
type FilterRule = model.FilterRule

func cloneRules(rules []FilterRule) []FilterRule {
	result := slices.Clone(rules)
	for i := range result {
		result[i].Value = slices.Clone(result[i].Value)
	}
	return result
}

func failedRule(rules []FilterRule, envelope ActivationEnvelope) int {
	for i, rule := range rules {
		if !matchesRule(rule, envelope) {
			return i
		}
	}
	return -1
}

func matchesRule(r FilterRule, e ActivationEnvelope) bool {
	if len(r.Value) == 0 {
		return false
	}
	field := strings.TrimSpace(r.Field)
	value, ok := lookupEnvelopeDataPath(e.Data, strings.TrimPrefix(field, "data."))
	if entry, known := triggerFilterEntryFromPath(field, ""); known && entry.field != triggerFilterFieldData {
		value, ok = entry.value(e)
	}
	if r.Op == "exists" {
		return (ok && value != nil) == strings.EqualFold(r.Value[0], "true")
	}
	if !ok || value == nil {
		return false
	}
	negative := r.Op == opNotEquals || r.Op == opNotContains
	match := func(v any) bool {
		text, valid := stringifyEnvelopeValue(v)
		return valid && matchOperand(r, text)
	}
	switch v := value.(type) {
	case []string:
		return slices.ContainsFunc(v, func(s string) bool { return match(s) }) != negative
	case []any:
		return slices.ContainsFunc(v, match) != negative
	default:
		text, valid := stringifyEnvelopeValue(v)
		return valid && matchOperand(r, text) != negative
	}
}

func matchOperand(r FilterRule, got string) bool {
	want := r.Value[0]
	switch r.Op {
	case "equals", opNotEquals:
		return strings.EqualFold(got, want)
	case "contains", opNotContains:
		return strings.Contains(strings.ToLower(got), strings.ToLower(want))
	case "starts_with":
		return strings.HasPrefix(strings.ToLower(got), strings.ToLower(want))
	case "in":
		return slices.ContainsFunc(r.Value, func(s string) bool { return strings.EqualFold(got, s) })
	case "gt", "lt":
		order := compareOperands(got, want)
		return r.Op == "gt" && order > 0 || r.Op == "lt" && order < 0
	}
	return false
}

func compareOperands(a, b string) int {
	x, err := strconv.ParseFloat(a, 64)
	y, other := strconv.ParseFloat(b, 64)
	if err == nil && other == nil && !math.IsNaN(x) && !math.IsNaN(y) && !math.IsInf(x, 0) && !math.IsInf(y, 0) {
		return cmp.Compare(x, y)
	}
	parse := func(v string) (time.Time, error) {
		if len(v) == len(time.DateOnly) {
			return time.Parse(time.DateOnly, v)
		}
		return time.Parse(time.RFC3339Nano, v)
	}
	first, err := parse(a)
	second, other := parse(b)
	if err != nil || other != nil {
		return 0
	}
	return first.Compare(second)
}

func sameRules(a, b []FilterRule) bool {
	return slices.EqualFunc(a, b, func(x, y FilterRule) bool {
		return x.Field == y.Field && x.Op == y.Op && slices.Equal(x.Value, y.Value)
	})
}

func samePrecheck(a, b *Precheck) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Kind == b.Kind && a.RunOnFirst == b.RunOnFirst && slices.Equal(a.With, b.With) &&
		sameRules(a.Filter, b.Filter)
}
