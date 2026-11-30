package acp

import (
	"strings"

	acpsdk "github.com/coder/acp-go-sdk"
)

const (
	booleanFalseText = "false"
	booleanTrueText  = "true"
)

// SessionConfigOptionKind identifies the ACP config option shape Compozy exposes.
type SessionConfigOptionKind string

const (
	// SessionConfigOptionKindSelect is a single-value ACP config selector.
	SessionConfigOptionKindSelect SessionConfigOptionKind = "select"
	// SessionConfigOptionKindBoolean is an ACP boolean config toggle.
	SessionConfigOptionKindBoolean SessionConfigOptionKind = "boolean"
)

// SessionConfigOption captures one active ACP session config option.
type SessionConfigOption struct {
	ID          string
	Label       string
	Description string
	Category    string
	Kind        SessionConfigOptionKind
	// ReadOnly marks discovery-only options that do not have a matching ACP
	// mutation method. They remain visible for validation and inspection.
	ReadOnly       bool
	CurrentValueID string
	CurrentBool    *bool
	Values         []SessionConfigOptionValue
}

// SessionConfigOptionValue captures one selectable value for an ACP config option.
type SessionConfigOptionValue struct {
	Value       string
	Label       string
	Description string
	GroupID     string
	GroupLabel  string
}

// CloneSessionConfigOptions returns a deep copy of session config options.
func CloneSessionConfigOptions(options []SessionConfigOption) []SessionConfigOption {
	if len(options) == 0 {
		return nil
	}
	cloned := make([]SessionConfigOption, 0, len(options))
	for _, option := range options {
		cloned = append(cloned, cloneSessionConfigOption(option))
	}
	return cloned
}

func cloneSessionConfigOption(option SessionConfigOption) SessionConfigOption {
	cloned := option
	if option.CurrentBool != nil {
		cloned.CurrentBool = new(*option.CurrentBool)
	}
	cloned.Values = append([]SessionConfigOptionValue(nil), option.Values...)
	return cloned
}

func sessionConfigOptionsFromSDK(options []acpsdk.SessionConfigOption) []SessionConfigOption {
	if len(options) == 0 {
		return nil
	}
	converted := make([]SessionConfigOption, 0, len(options))
	for _, option := range options {
		if convertedOption, ok := sessionConfigOptionFromSDK(option); ok {
			converted = append(converted, convertedOption)
		}
	}
	return converted
}

func sessionConfigOptionFromSDK(option acpsdk.SessionConfigOption) (SessionConfigOption, bool) {
	switch {
	case option.Select != nil:
		selectOption := option.Select
		id := strings.TrimSpace(string(selectOption.Id))
		if id == "" {
			return SessionConfigOption{}, false
		}
		return SessionConfigOption{
			ID:             id,
			Label:          strings.TrimSpace(selectOption.Name),
			Description:    trimStringPointer(selectOption.Description),
			Category:       trimConfigOptionCategory(selectOption.Category),
			Kind:           SessionConfigOptionKindSelect,
			CurrentValueID: strings.TrimSpace(string(selectOption.CurrentValue)),
			Values:         sessionConfigValuesFromSDK(selectOption.Options),
		}, true
	case option.Boolean != nil:
		booleanOption := option.Boolean
		id := strings.TrimSpace(string(booleanOption.Id))
		if id == "" {
			return SessionConfigOption{}, false
		}
		return SessionConfigOption{
			ID:          id,
			Label:       strings.TrimSpace(booleanOption.Name),
			Description: trimStringPointer(booleanOption.Description),
			Category:    trimConfigOptionCategory(booleanOption.Category),
			Kind:        SessionConfigOptionKindBoolean,
			CurrentBool: new(booleanOption.CurrentValue),
		}, true
	default:
		return SessionConfigOption{}, false
	}
}

func trimConfigOptionCategory(value *acpsdk.SessionConfigOptionCategory) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(string(*value))
}

func sessionConfigValuesFromSDK(options acpsdk.SessionConfigSelectOptions) []SessionConfigOptionValue {
	var values []SessionConfigOptionValue
	seen := make(map[string]struct{})
	appendValue := func(value SessionConfigOptionValue) {
		if _, exists := seen[value.Value]; exists {
			return
		}
		seen[value.Value] = struct{}{}
		values = append(values, value)
	}
	if options.Ungrouped != nil {
		for _, value := range *options.Ungrouped {
			appendValue(sessionConfigValueFromSDK(value, "", ""))
		}
	}
	if options.Grouped != nil {
		for _, group := range *options.Grouped {
			groupID := strings.TrimSpace(string(group.Group))
			groupLabel := strings.TrimSpace(group.Name)
			for _, value := range group.Options {
				appendValue(sessionConfigValueFromSDK(value, groupID, groupLabel))
			}
		}
	}
	return values
}

func sessionConfigValueFromSDK(
	value acpsdk.SessionConfigSelectOption,
	groupID string,
	groupLabel string,
) SessionConfigOptionValue {
	return SessionConfigOptionValue{
		Value:       strings.TrimSpace(string(value.Value)),
		Label:       strings.TrimSpace(value.Name),
		Description: trimStringPointer(value.Description),
		GroupID:     groupID,
		GroupLabel:  groupLabel,
	}
}

func trimStringPointer(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

func findModelConfigOption(options []SessionConfigOption) (SessionConfigOption, bool) {
	if option, ok := findSelectConfigOption(options, sessionConfigModelKey); ok {
		return option, true
	}
	return findSelectConfigOptionByCategory(options, string(acpsdk.SessionConfigOptionCategoryModel))
}

// ModelConfigOption returns the ACP select option that controls the session model.
func ModelConfigOption(options []SessionConfigOption) (SessionConfigOption, bool) {
	return findModelConfigOption(options)
}

// findReasoningConfigOption uses the shared identifier and standard-category matching contract.
func findReasoningConfigOption(options []SessionConfigOption) (SessionConfigOption, bool) {
	if option, ok := findSelectConfigOption(options, "reasoning_effort", "effort"); ok {
		return option, true
	}
	return findSelectConfigOptionByCategory(options, string(acpsdk.SessionConfigOptionCategoryThoughtLevel))
}

// ReasoningConfigOption returns the provider's model-specific thought-level selector.
func ReasoningConfigOption(options []SessionConfigOption) (SessionConfigOption, bool) {
	return findReasoningConfigOption(options)
}

func findSelectConfigOptionByCategory(options []SessionConfigOption, category string) (SessionConfigOption, bool) {
	for _, option := range options {
		if option.Kind == SessionConfigOptionKindSelect && strings.TrimSpace(option.Category) == category {
			return option, true
		}
	}
	return SessionConfigOption{}, false
}

func findSelectConfigOption(options []SessionConfigOption, candidateIDs ...string) (SessionConfigOption, bool) {
	for _, candidateID := range candidateIDs {
		for _, option := range options {
			if option.Kind != SessionConfigOptionKindSelect {
				continue
			}
			if strings.TrimSpace(option.ID) == candidateID {
				return option, true
			}
		}
	}
	return SessionConfigOption{}, false
}

func findConfigOptionByID(options []SessionConfigOption, id string) (SessionConfigOption, bool) {
	id = strings.TrimSpace(id)
	if id == "" || countConfigOptionID(options, id) != 1 {
		return SessionConfigOption{}, false
	}
	for _, option := range options {
		if strings.TrimSpace(option.ID) == id {
			return option, true
		}
	}
	return SessionConfigOption{}, false
}

func countConfigOptionID(options []SessionConfigOption, id string) int {
	count := 0
	for _, option := range options {
		if strings.TrimSpace(option.ID) == strings.TrimSpace(id) {
			count++
		}
	}
	return count
}

func configOptionAllowsValue(option SessionConfigOption, value string) bool {
	value = strings.TrimSpace(value)
	if value == "" || option.Kind != SessionConfigOptionKindSelect {
		return false
	}
	for _, candidate := range option.Values {
		if strings.TrimSpace(candidate.Value) == value {
			return true
		}
	}
	return false
}
