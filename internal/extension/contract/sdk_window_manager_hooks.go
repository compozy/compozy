package contract

import "github.com/compozy/compozy/internal/hooks"

func windowManagerNamedHookTypes() map[string]NamedType {
	return map[string]NamedType{
		"WindowManagerTabSplitPayload": {
			Name:  "WindowManagerTabSplitPayload",
			Value: hooks.WindowManagerTabSplitPayload{},
		},
		"WindowManagerTabUnsplitPayload": {
			Name:  "WindowManagerTabUnsplitPayload",
			Value: hooks.WindowManagerTabUnsplitPayload{},
		},
		"WindowManagerTabActivatedPayload": {
			Name:  "WindowManagerTabActivatedPayload",
			Value: hooks.WindowManagerTabActivatedPayload{},
		},
		"WindowManagerLayoutAppliedPayload": {
			Name:  "WindowManagerLayoutAppliedPayload",
			Value: hooks.WindowManagerLayoutAppliedPayload{},
		},
		"WindowManagerDesktopCreatedPayload": {
			Name:  "WindowManagerDesktopCreatedPayload",
			Value: hooks.WindowManagerDesktopCreatedPayload{},
		},
		"WindowManagerDesktopDeletedPayload": {
			Name:  "WindowManagerDesktopDeletedPayload",
			Value: hooks.WindowManagerDesktopDeletedPayload{},
		},
		"WindowManagerWindowMovedPayload": {
			Name:  "WindowManagerWindowMovedPayload",
			Value: hooks.WindowManagerWindowMovedPayload{},
		},
		"WindowManagerWindowOpenedPayload": {
			Name:  "WindowManagerWindowOpenedPayload",
			Value: hooks.WindowManagerWindowOpenedPayload{},
		},
		"WindowManagerWindowClosedPayload": {
			Name:  "WindowManagerWindowClosedPayload",
			Value: hooks.WindowManagerWindowClosedPayload{},
		},
		"WindowManagerObservationPatch": {
			Name:  "WindowManagerObservationPatch",
			Value: hooks.WindowManagerObservationPatch{},
		},
	}
}
