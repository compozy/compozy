package cases

import (
	"slices"
	"strings"
)

// RuleSignalKeys marks signals that the delegating agent named itself.
const RuleSignalKeys = "signal_keys"

type AttributionInput struct {
	SignalKeys     []string
	PickKeys       []string
	CallerKeys     []string
	Title          string
	IdempotencyKey string
}

type Attribution struct {
	Keys        []string
	Evidence    string
	Rule        string
	Shared      bool
	UnknownKeys []string
}

func Attribute(in AttributionInput) Attribution {
	pick := uniqueKeys(in.PickKeys)
	result := Attribution{Evidence: evidenceDerived}
	for _, key := range uniqueKeys(in.SignalKeys) {
		if slices.Contains(pick, key) {
			result.Keys = append(result.Keys, key)
		} else {
			result.UnknownKeys = append(result.UnknownKeys, key)
		}
	}
	if len(result.Keys) > 0 {
		result.Evidence, result.Rule = evidenceRecorded, RuleSignalKeys
		return result
	}
	if len(pick) == 1 {
		result.Keys, result.Rule = pick, "single_signal_pick"
		return result
	}
	caller := uniqueKeys(in.CallerKeys)
	if len(caller) == 1 && slices.Contains(pick, caller[0]) {
		result.Keys, result.Rule = caller, "inherited_from_caller"
		return result
	}
	for _, key := range pick {
		if containsSignalKey(in.Title, key) || containsSignalKey(in.IdempotencyKey, key) {
			result.Keys = append(result.Keys, key)
		}
	}
	if len(result.Keys) == 1 {
		result.Rule = "unique_signal_key"
		return result
	}
	result.Keys, result.Rule, result.Shared = pick, "shared", true
	return result
}

func uniqueKeys(keys []string) []string {
	result := slices.Clone(keys)
	slices.Sort(result)
	result = slices.Compact(result)
	return slices.DeleteFunc(result, func(key string) bool { return key == "" })
}

func containsSignalKey(text, key string) bool {
	if key == "" {
		return false
	}
	for offset := 0; offset < len(text); {
		index := strings.Index(text[offset:], key)
		if index < 0 {
			return false
		}
		start := offset + index
		end := start + len(key)
		if (start == 0 || !keyByte(text[start-1])) && (end == len(text) || !keyByte(text[end])) {
			return true
		}
		offset = start + 1
	}
	return false
}

func keyByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' ||
		strings.ContainsRune("._:/#@+-", rune(b))
}
