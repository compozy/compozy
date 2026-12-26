package cli

import (
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/spf13/cobra"
)

type windowMoveFlagValues struct {
	windowID    string
	destination string
	targetID    string
	targetTabID string
	placement   string
	moveGroup   bool
}

func newWindowMoveCommand(deps commandDeps) *cobra.Command {
	var flags windowManagerMutationFlags
	var values windowMoveFlagValues
	cmd := &cobra.Command{
		Use:   windowManagerMoveKey,
		Short: "Move a window or tab to an explicit destination",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runWindowMoveCommand(cmd, deps, flags, values)
		},
	}
	flags.add(cmd)
	cmd.Flags().StringVar(&values.windowID, "id", "", "Window ID")
	cmd.Flags().StringVar(&values.destination, "desktop", "", "Destination desktop ID")
	cmd.Flags().StringVar(&values.targetTabID, "tab", "", "Target tab for root-edge placement")
	cmd.Flags().StringVar(&values.targetID, automationTargetKey, "", "Target window for structural placement")
	cmd.Flags().StringVar(
		&values.placement,
		"placement",
		string(windowmanager.DropTab),
		"Placement: tab, before, after, left, right, top, bottom, or center",
	)
	cmd.Flags().BoolVar(&values.moveGroup, "group", false, "Move the complete tab")
	return cmd
}

func runWindowMoveCommand(
	cmd *cobra.Command,
	deps commandDeps,
	flags windowManagerMutationFlags,
	values windowMoveFlagValues,
) error {
	payload, err := windowMovePayload(cmd, values)
	if err != nil {
		return err
	}
	request, err := flags.request(cmd, deps, contract.WindowManagerCommandWindowMove, payload)
	if err != nil {
		return err
	}
	result, err := executeWindowManagerCommand(cmd, deps, request)
	if err != nil {
		return err
	}
	return writeCommandOutput(cmd, windowManagerResultBundle(&result))
}

func windowMovePayload(
	cmd *cobra.Command,
	values windowMoveFlagValues,
) (contract.WindowManagerMoveWindowPayload, error) {
	windowID, err := requiredWindowManagerFlag(values.windowID, "id")
	if err != nil {
		return contract.WindowManagerMoveWindowPayload{}, err
	}
	destination, err := requiredWindowManagerFlag(values.destination, "desktop")
	if err != nil {
		return contract.WindowManagerMoveWindowPayload{}, err
	}
	target, placement, err := windowMovePlacement(cmd, values)
	if err != nil {
		return contract.WindowManagerMoveWindowPayload{}, err
	}
	tab, err := optionalWindowManagerID[windowmanager.TabID](cmd, "tab", values.targetTabID)
	if err != nil {
		return contract.WindowManagerMoveWindowPayload{}, err
	}
	if tab != nil && target != nil {
		return contract.WindowManagerMoveWindowPayload{}, newWindowManagerCLIValidationError(
			windowManagerCLIValidationConflicting, "tab",
			cliErrorf("cli: --tab and --target are mutually exclusive"),
		)
	}
	return contract.WindowManagerMoveWindowPayload{
		WindowID:             windowmanager.WindowID(windowID),
		DestinationDesktopID: windowmanager.DesktopID(destination),
		TargetWindowID:       target,
		TargetTabID:          tab,
		Placement:            placement,
		MoveGroup:            values.moveGroup,
	}, nil
}

func windowMovePlacement(
	cmd *cobra.Command,
	values windowMoveFlagValues,
) (*windowmanager.WindowID, windowmanager.DropPlacement, error) {
	placement := windowmanager.DropPlacement(strings.TrimSpace(values.placement))
	if !isWindowManagerDropPlacement(placement) {
		return nil, "", newWindowManagerCLIValidationError(
			windowManagerCLIValidationUnsupported, "placement",
			cliErrorf("cli: unsupported --placement %q", values.placement),
		)
	}
	target, err := optionalWindowManagerID[windowmanager.WindowID](cmd, automationTargetKey, values.targetID)
	if err != nil {
		return nil, "", err
	}
	if placement != windowmanager.DropTab && target == nil &&
		strings.TrimSpace(values.targetTabID) == "" {
		return nil, "", newWindowManagerCLIValidationError(windowManagerCLIValidationRequired, automationTargetKey,
			cliErrorf("cli: --target or --tab is required for structural placement"))
	}
	return target, placement, nil
}

func newWindowSwapCommand(deps commandDeps) *cobra.Command {
	var flags windowManagerMutationFlags
	var firstID, secondID string
	cmd := &cobra.Command{
		Use: "swap", Short: "Swap two window placements", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			firstID, err := requiredWindowManagerFlag(firstID, "first")
			if err != nil {
				return err
			}
			secondID, err := requiredWindowManagerFlag(secondID, "second")
			if err != nil {
				return err
			}
			request, err := flags.request(
				cmd,
				deps,
				contract.WindowManagerCommandWindowSwap,
				contract.WindowManagerSwapWindowsPayload{
					FirstWindowID: windowmanager.WindowID(firstID), SecondWindowID: windowmanager.WindowID(secondID),
				},
			)
			if err != nil {
				return err
			}
			result, err := executeWindowManagerCommand(cmd, deps, request)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, windowManagerResultBundle(&result))
		},
	}
	flags.add(cmd)
	cmd.Flags().StringVar(&firstID, "first", "", "First window ID")
	cmd.Flags().StringVar(&secondID, "second", "", "Second window ID")
	return cmd
}

func isWindowManagerDropPlacement(placement windowmanager.DropPlacement) bool {
	switch placement {
	case windowmanager.DropTab, windowmanager.DropBefore, windowmanager.DropAfter,
		windowmanager.DropLeft, windowmanager.DropRight, windowmanager.DropTop,
		windowmanager.DropBottom, windowmanager.DropCenter:
		return true
	default:
		return false
	}
}
