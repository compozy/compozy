package session

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/compozy/compozy/internal/acp"
	compozyconfig "github.com/compozy/compozy/internal/config"
)

// applyResolvedRuntimeDefaults materializes the effective session runtime in
// provider/project -> agent -> session order. Prompt selections are rebuilt as
// session specs and therefore form the final overlay through the same path.
func (s *sessionStartSpec) applyResolvedRuntimeDefaults(
	resolved compozyconfig.ResolvedAgent,
	permissions compozyconfig.PermissionMode,
	authoredOptions []compozyconfig.ACPOptionSelection,
	dropInheritedUnrestricted bool,
) error {
	if s == nil {
		return nil
	}
	if s.speed == "" {
		s.speed = resolved.SpeedValue()
	}
	normalizedSpeed, err := normalizeRequestedSpeed(s.speed)
	if err != nil {
		return fmt.Errorf("session: resolve runtime speed: %w", err)
	}
	s.speed = normalizedSpeed

	agentOptions := ACPOptionSelectionsFromConfig(resolved.ACPOptionsValue())
	if compozyconfig.ExcludesInheritedUnrestrictedACPOptions(
		resolved.Provider, permissions, authoredOptions, dropInheritedUnrestricted,
	) {
		agentOptions = RestrictInheritedACPOptions(resolved.Provider, permissions, agentOptions)
	}
	merged, err := MergeRuntimeACPOptions(agentOptions, s.acpOptions)
	if err != nil {
		return fmt.Errorf("session: resolve runtime ACP options: %w", err)
	}
	s.acpOptions = merged
	return nil
}

// excludeInheritedUnrestrictedOptions removes unrestricted options the session inherited from its
// agent once the effective level no longer admits them. Options the session requested stay, so the
// start still refuses an explicit unrestricted selection below approve-all.
func (s *sessionStartSpec) excludeInheritedUnrestrictedOptions(
	provider string,
	permissions compozyconfig.PermissionMode,
	authoredOptions []compozyconfig.ACPOptionSelection,
	requested []acp.SessionConfigOptionSelection,
	dropInheritedUnrestricted bool,
) {
	if s == nil || !compozyconfig.ExcludesInheritedUnrestrictedACPOptions(
		provider, permissions, authoredOptions, dropInheritedUnrestricted,
	) {
		return
	}
	s.acpOptions = slices.DeleteFunc(s.acpOptions, func(option acp.SessionConfigOptionSelection) bool {
		return compozyconfig.IsUnrestrictedACPOption(provider, option.ID, option.ValueID) &&
			!slices.ContainsFunc(requested, func(selection acp.SessionConfigOptionSelection) bool {
				return selection.ID == option.ID
			})
	})
}

// RestrictInheritedACPOptions keeps inherited ACP options allowed by the session's permission mode.
func RestrictInheritedACPOptions(
	provider string,
	permissions compozyconfig.PermissionMode,
	options []acp.SessionConfigOptionSelection,
) []acp.SessionConfigOptionSelection {
	if permissions == compozyconfig.PermissionModeApproveAll {
		return options
	}
	return slices.DeleteFunc(slices.Clone(options), func(option acp.SessionConfigOptionSelection) bool {
		return compozyconfig.IsUnrestrictedACPOption(provider, option.ID, option.ValueID)
	})
}

// MergeRuntimeACPOptions merges base ACP options with explicit runtime overrides in option ID order.
func MergeRuntimeACPOptions(
	base []acp.SessionConfigOptionSelection,
	overrides []acp.SessionConfigOptionSelection,
) ([]acp.SessionConfigOptionSelection, error) {
	if len(base) == 0 && len(overrides) == 0 {
		return nil, nil
	}
	merged := make(map[string]acp.SessionConfigOptionSelection, len(base)+len(overrides))
	for _, layer := range [][]acp.SessionConfigOptionSelection{base, overrides} {
		normalized, err := acp.NormalizeSessionConfigOptionSelections(layer)
		if err != nil {
			return nil, err
		}
		for _, selection := range normalized {
			merged[selection.ID] = selection
		}
	}
	result := make([]acp.SessionConfigOptionSelection, 0, len(merged))
	for _, selection := range merged {
		result = append(result, selection)
	}
	slices.SortFunc(result, func(left acp.SessionConfigOptionSelection, right acp.SessionConfigOptionSelection) int {
		return cmp.Compare(left.ID, right.ID)
	})
	return result, nil
}
