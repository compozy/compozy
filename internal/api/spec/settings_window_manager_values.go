package spec

import (
	"reflect"

	"github.com/compozy/compozy/internal/api/contract"
)

func withSettingsWindowManagerSchemaEnumValues(
	values map[reflect.Type][]string,
) map[reflect.Type][]string {
	values[reflect.TypeFor[contract.SettingsWindowNewPolicy]()] =
		settingsWindowNewPolicyValues()
	values[reflect.TypeFor[contract.SettingsWindowSmallViewportPolicy]()] =
		settingsWindowSmallViewportPolicyValues()
	values[reflect.TypeFor[contract.SettingsWindowFocusPolicy]()] =
		settingsWindowFocusPolicyValues()
	values[reflect.TypeFor[contract.SettingsWindowDragModifier]()] =
		settingsWindowDragModifierValues()
	values[reflect.TypeFor[contract.SettingsWindowDesktopTransition]()] =
		settingsWindowDesktopTransitionValues()
	values[reflect.TypeFor[contract.WindowManagerInsertEdge]()] = contract.WindowManagerInsertEdges()
	return values
}

func settingsWindowNewPolicyValues() []string {
	return []string{
		string(contract.SettingsWindowNewPolicyBesideFocus),
		string(contract.SettingsWindowNewPolicyTab),
	}
}

func settingsWindowSmallViewportPolicyValues() []string {
	return []string{
		string(contract.SettingsWindowSmallViewportPolicyStack),
		string(contract.SettingsWindowSmallViewportPolicyReject),
	}
}

func settingsWindowFocusPolicyValues() []string {
	return []string{
		string(contract.SettingsWindowFocusPolicyClickDirectional),
		string(contract.SettingsWindowFocusPolicyDirectional),
	}
}

func settingsWindowDragModifierValues() []string {
	return []string{
		string(contract.SettingsWindowDragModifierAlt),
		string(contract.SettingsWindowDragModifierControl),
		string(contract.SettingsWindowDragModifierMeta),
		string(contract.SettingsWindowDragModifierShift),
		string(contract.SettingsWindowDragModifierNone),
	}
}

func settingsWindowDesktopTransitionValues() []string {
	return []string{
		string(contract.SettingsWindowDesktopTransitionSlide),
		string(contract.SettingsWindowDesktopTransitionCrossfade),
		string(contract.SettingsWindowDesktopTransitionInstant),
	}
}
