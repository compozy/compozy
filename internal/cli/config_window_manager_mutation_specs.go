package cli

import (
	"strings"
)

type windowManagerMutationSpec struct {
	kind configSetValueKind
}

var windowManagerMutationSpecs = map[string]windowManagerMutationSpec{
	"new_window_policy":     {kind: configSetString},
	"small_viewport_policy": {kind: configSetString},
	"focus_policy":          {kind: configSetString},
	"focus_wrap":            {kind: configSetBool},
	"focus_follows_pointer": {kind: configSetBool},
	"swap_modifier":         {kind: configSetString},
	"history_limit":         {kind: configSetInt},
	"nav_stack_limit":       {kind: configSetInt},
	"closed_entry_limit":    {kind: configSetInt},
	"desktop_transition":    {kind: configSetString},
	"gaps.inner":            {kind: configSetInt},
	"gaps.top":              {kind: configSetInt},
	"gaps.right":            {kind: configSetInt},
	"gaps.bottom":           {kind: configSetInt},
	"gaps.left":             {kind: configSetInt},
}

var windowManagerShortcutMutationSpec = windowManagerMutationSpec{kind: configSetStringOrStringSlice}
var windowManagerGlobalShortcutMutationSpec = windowManagerMutationSpec{kind: configSetString}

func lookupWindowManagerMutationSpec(path []string) (windowManagerMutationSpec, bool) {
	if len(path) < 2 || len(path) > 3 || path[0] != configWindowManagerKey {
		return windowManagerMutationSpec{}, false
	}
	if len(path) == 3 && path[1] == configWindowManagerShortcutsKey {
		return windowManagerShortcutMutationSpec, true
	}
	if len(path) == 3 && path[1] == configWindowManagerGlobalShortcutsKey {
		return windowManagerGlobalShortcutMutationSpec, true
	}
	spec, ok := windowManagerMutationSpecs[strings.Join(path[1:], ".")]
	return spec, ok
}
