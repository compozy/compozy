package cli

import (
	"math"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/windowmanager"
	"github.com/spf13/cobra"
)

type windowManagerArrangeResourcePayload struct {
	ResourceID string `json:"resource_id"`
}

func newLayoutArrangeCommand(deps commandDeps) *cobra.Command {
	var flags windowManagerMutationFlags
	var desktopID, arrangement, resourceID string
	var windowIDs []string
	cmd := &cobra.Command{
		Use:   windowManagerArrangeKey,
		Short: "Arrange explicit windows or apply a declarative layout resource",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			payload, err := resolveWindowManagerArrangePayload(
				cmd,
				desktopID,
				windowIDs,
				arrangement,
				resourceID,
			)
			if err != nil {
				return err
			}
			request, err := flags.request(
				cmd,
				deps,
				contract.WindowManagerCommandLayoutArrange,
				payload,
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
	cmd.Flags().StringVar(&desktopID, desktopCommandKey, "", "Desktop ID")
	cmd.Flags().StringArrayVar(&windowIDs, windowCommandKey, nil, "Participant window ID; repeat for each window")
	cmd.Flags().StringVar(
		&arrangement,
		windowManagerArrangementFlag,
		"",
		"Arrangement: horizontal, vertical, grid, or main_stack",
	)
	cmd.Flags().StringVar(&resourceID, windowManagerResourceFlag, "", "Declarative layout resource ID")
	return cmd
}

func resolveWindowManagerArrangePayload(
	cmd *cobra.Command,
	desktopID string,
	windowIDs []string,
	arrangement string,
	resourceID string,
) (any, error) {
	if cmd.Flags().Changed(windowManagerResourceFlag) {
		resourceID, err := requiredWindowManagerFlag(resourceID, windowManagerResourceFlag)
		if err != nil {
			return nil, err
		}
		inlineFlags := []string{
			desktopCommandKey,
			windowCommandKey,
			windowManagerArrangementFlag,
		}
		for _, flagName := range inlineFlags {
			if cmd.Flags().Changed(flagName) {
				return nil, newWindowManagerCLIValidationError(
					windowManagerCLIValidationConflicting,
					windowManagerResourceFlag,
					cliErrorf("cli: --resource cannot be combined with --%s", flagName),
				)
			}
		}
		return windowManagerArrangeResourcePayload{ResourceID: resourceID}, nil
	}

	desktopID, err := requiredWindowManagerFlag(desktopID, desktopCommandKey)
	if err != nil {
		return nil, err
	}
	participants, err := requiredWindowManagerIDs(windowIDs, windowCommandKey)
	if err != nil {
		return nil, err
	}
	arrangementValue, err := requiredWindowManagerFlag(arrangement, windowManagerArrangementFlag)
	if err != nil {
		return nil, err
	}
	arrangementKind := windowmanager.Arrangement(arrangementValue)
	if !isWindowManagerArrangement(arrangementKind) {
		return nil, cliErrorf("cli: unsupported --arrangement %q", arrangement)
	}
	return contract.WindowManagerArrangeLayoutPayload{
		DesktopID: windowmanager.DesktopID(desktopID), WindowIDs: participants,
		Arrangement: arrangementKind,
	}, nil
}

func newLayoutResizeCommand(deps commandDeps) *cobra.Command {
	var flags windowManagerMutationFlags
	var splitID string
	var boundary int
	var delta float64
	cmd := &cobra.Command{
		Use: windowManagerResizeKey, Short: "Resize one shared split boundary", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			splitID, err := requiredWindowManagerFlag(splitID, "split")
			if err != nil {
				return err
			}
			if !cmd.Flags().Changed("boundary") {
				return cliErrorf("cli: --boundary is required")
			}
			if boundary < 0 {
				return cliErrorf("cli: --boundary must be nonnegative")
			}
			if !cmd.Flags().Changed("delta") {
				return cliErrorf("cli: --delta is required")
			}
			if math.IsNaN(delta) || math.IsInf(delta, 0) {
				return cliErrorf("cli: --delta must be finite")
			}
			request, err := flags.request(
				cmd,
				deps,
				contract.WindowManagerCommandLayoutResize,
				contract.WindowManagerResizeLayoutPayload{
					SplitID: windowmanager.NodeID(splitID), BoundaryIndex: boundary, Delta: delta,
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
	cmd.Flags().StringVar(&splitID, "split", "", "Split node ID")
	cmd.Flags().IntVar(&boundary, "boundary", 0, "Zero-based boundary between adjacent children")
	cmd.Flags().Float64Var(&delta, "delta", 0, "Normalized weight transferred from right to left")
	return cmd
}

func newLayoutBalanceCommand(deps commandDeps) *cobra.Command {
	var flags windowManagerMutationFlags
	var splitID, tabID string
	cmd := &cobra.Command{
		Use: "balance", Short: "Equalize one split or every split in a tab", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			splitSet := strings.TrimSpace(splitID) != ""
			tabSet := strings.TrimSpace(tabID) != ""
			if splitSet == tabSet {
				return cliErrorf("cli: exactly one of --tab or --split is required")
			}
			var split *windowmanager.NodeID
			if splitSet {
				split = new(windowmanager.NodeID(strings.TrimSpace(splitID)))
			}
			request, err := flags.request(
				cmd,
				deps,
				contract.WindowManagerCommandLayoutBalance,
				contract.WindowManagerBalanceLayoutPayload{
					SplitID: split, TabID: windowManagerBalanceTabID(tabID),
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
	cmd.Flags().StringVar(&tabID, "tab", "", "Tab ID")
	cmd.Flags().StringVar(&splitID, "split", "", "Split node ID")
	return cmd
}

func newLayoutUndoCommand(deps commandDeps) *cobra.Command {
	return newLayoutHistoryCommand(
		deps,
		"undo",
		"Undo the latest workspace layout operation",
		contract.WindowManagerCommandLayoutUndo,
		contract.WindowManagerUndoLayoutPayload{},
	)
}

func newLayoutRedoCommand(deps commandDeps) *cobra.Command {
	return newLayoutHistoryCommand(
		deps,
		"redo",
		"Redo the latest undone layout operation",
		contract.WindowManagerCommandLayoutRedo,
		contract.WindowManagerRedoLayoutPayload{},
	)
}

func newLayoutHistoryCommand(
	deps commandDeps,
	use string,
	short string,
	commandID contract.WindowManagerCommandID,
	payload any,
) *cobra.Command {
	var flags windowManagerMutationFlags
	cmd := &cobra.Command{
		Use: use, Short: short, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			request, err := flags.request(cmd, deps, commandID, payload)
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
	return cmd
}

func isWindowManagerArrangement(arrangement windowmanager.Arrangement) bool {
	switch arrangement {
	case windowmanager.ArrangementHorizontal, windowmanager.ArrangementVertical,
		windowmanager.ArrangementGrid, windowmanager.ArrangementMainStack:
		return true
	default:
		return false
	}
}

func windowManagerBalanceTabID(value string) *windowmanager.TabID {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return new(windowmanager.TabID(strings.TrimSpace(value)))
}
