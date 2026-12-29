package cli

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// collapseWorkspaceScopedHooks keeps one entry per set of hooks that differ only in their
// workspace matcher and pipeline order, at the lowest order of the set.
func collapseWorkspaceScopedHooks(hooks []HookCatalogRecord) []HookCatalogRecord {
	collapsed := make([]HookCatalogRecord, 0, len(hooks))
	index := make(map[string]int, len(hooks))
	for _, hook := range hooks {
		key := workspaceScopedHookKey(hook)
		if at, ok := index[key]; ok {
			collapsed[at].Order = min(collapsed[at].Order, hook.Order)
			continue
		}
		index[key] = len(collapsed)
		collapsed = append(collapsed, hook)
	}
	return collapsed
}

func workspaceScopedHookKey(hook HookCatalogRecord) string {
	hook.Order = 0
	hook.Matcher.WorkspaceID = ""
	hook.Matcher.WorkspaceRoot = ""
	encoded, err := json.Marshal(hook)
	if err != nil {
		return fmt.Sprintf("%#v", hook)
	}
	return string(encoded)
}

func humanHookValue(value string) string {
	return OutputHuman.domainLabel("hook.", value)
}

func (format OutputFormat) hookCatalogStateLabel(item HookCatalogRecord) string {
	if item.ApprovalState == cliWaitingKey {
		if format == OutputHuman {
			return format.label("Waiting for approval")
		}
		return item.ApprovalState
	}
	if !item.Retired {
		return format.domainLabel("hook.", cliActiveKey)
	}
	if replacement := strings.TrimSpace(item.RetirementReplacement); replacement != "" {
		return fmt.Sprintf(format.label("retired (use %s)"), replacement)
	}
	return format.label("retired")
}

func hookListBundle(hooks []HookCatalogRecord) outputBundle {
	return listBundle(
		hooks,
		hooks,
		"Hooks",
		[]string{
			"Order",
			automationNameValue,
			hooksEventValue,
			authoredContextSourceValue,
			cliOutputModeValue,
			cliPriorityValue,
			cliOutputStateValue,
		},
		"hooks",
		[]string{
			hooksOrderKey,
			automationNameKey,
			hooksEventKey,
			automationSourceKey,
			"skill_source",
			hooksModeKey,
			configRequiredKey,
			"priority",
			cliOutputStateKey,
		},
		func(item HookCatalogRecord) []string {
			return []string{
				OutputHuman.count(item.Order),
				stringOrDash(item.Name),
				stringOrDash(item.Event),
				stringOrDash(humanHookValue(item.Source)),
				stringOrDash(humanHookValue(item.Mode)),
				OutputHuman.count(item.Priority),
				OutputHuman.hookCatalogStateLabel(item),
			}
		},
		func(item HookCatalogRecord) []string {
			return []string{
				strconv.Itoa(item.Order),
				item.Name,
				item.Event,
				item.Source,
				item.SkillSource,
				item.Mode,
				strconv.FormatBool(item.Required),
				strconv.Itoa(item.Priority),
				OutputToon.hookCatalogStateLabel(item),
			}
		},
	)
}
