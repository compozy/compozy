package cli

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"

	"github.com/oklog/ulid/v2"
	"github.com/spf13/cobra"

	"github.com/compozy/compozy/internal/api/contract"
)

const (
	movePhaseMoved = "moved"
)

const computerMovesAPI = "/api/session-moves"

type computerMoveClient interface {
	PreflightComputerMove(
		context.Context,
		contract.StartComputerMoveRequest,
	) (contract.ComputerMovePreflightResponse, error)
	StartComputerMove(context.Context, contract.StartComputerMoveRequest) (contract.StartComputerMoveResponse, error)
	GetComputerMove(context.Context, string) (contract.ComputerMoveStatusResponse, error)
	ListComputerMoves(context.Context, bool) (contract.ComputerMoveListResponse, error)
	CancelComputerMove(context.Context, string) (contract.CancelComputerMoveResponse, error)
	ConfirmComputerMove(
		context.Context,
		string,
		contract.ConfirmComputerMoveRequest,
	) (contract.ComputerMoveStatusResponse, error)
	DismissComputerMove(
		context.Context,
		string,
		contract.DismissComputerMoveRequest,
	) (contract.DismissComputerMoveResponse, error)
}

func (c *daemonClient) PreflightComputerMove(
	ctx context.Context,
	body contract.StartComputerMoveRequest,
) (contract.ComputerMovePreflightResponse, error) {
	var response contract.ComputerMovePreflightResponse
	err := c.doJSONWithClient(
		ctx,
		http.MethodPost,
		computerMovesAPI+"/preflight",
		nil,
		body,
		&response,
		c.streamHTTPClient(),
	)
	return response, err
}

func (c *daemonClient) StartComputerMove(
	ctx context.Context,
	body contract.StartComputerMoveRequest,
) (contract.StartComputerMoveResponse, error) {
	var response contract.StartComputerMoveResponse
	err := c.doJSONWithClient(ctx, http.MethodPost, computerMovesAPI, nil, body, &response, c.streamHTTPClient())
	return response, err
}

func (c *daemonClient) GetComputerMove(ctx context.Context, id string) (contract.ComputerMoveStatusResponse, error) {
	var response contract.ComputerMoveStatusResponse
	err := c.doJSON(ctx, http.MethodGet, computerMovesAPI+"/"+url.PathEscape(id), nil, nil, &response)
	return response, err
}

func (c *daemonClient) ListComputerMoves(ctx context.Context, open bool) (contract.ComputerMoveListResponse, error) {
	var response contract.ComputerMoveListResponse
	query := url.Values{}
	if open {
		query.Set("state", "open")
	}
	err := c.doJSON(ctx, http.MethodGet, computerMovesAPI, query, nil, &response)
	return response, err
}

func (c *daemonClient) CancelComputerMove(ctx context.Context, id string) (contract.CancelComputerMoveResponse, error) {
	var response contract.CancelComputerMoveResponse
	err := c.doJSONWithClient(ctx, http.MethodPost, computerMovesAPI+"/"+url.PathEscape(id)+"/cancel",
		nil, nil, &response, c.streamHTTPClient())
	return response, err
}

func moveClient(deps commandDeps) (computerMoveClient, error) {
	client, err := clientFromDeps(deps)
	if err != nil {
		return nil, err
	}
	moves, ok := client.(computerMoveClient)
	if !ok {
		return nil, cliErrorf("the daemon client does not support computer moves")
	}
	return moves, nil
}

type moveComputerFlags struct {
	target, profile, message string
	yes, noWait, addProject  bool
}

func newSessionMoveToComputerCommand(deps commandDeps) *cobra.Command {
	var flags moveComputerFlags
	cmd := &cobra.Command{
		Use: "move-to-computer <session>", Short: "Continue a session on another computer",
		Long: moveToComputerLong, Example: moveToComputerExample,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runMoveToComputer(cmd, deps, args[0], flags)
		},
	}
	cmd.Flags().StringVar(&flags.target, "to", "", "Target computer name, id or local")
	cmd.Flags().StringVar(&flags.profile, "target-profile", "", "Target profile name or id")
	cmd.Flags().StringVar(&flags.message, "message", "", "First prompt on the target")
	cmd.Flags().BoolVar(&flags.addProject, "add-project", false, "Clone the project on the target when it is missing")
	cmd.Flags().BoolVar(&flags.yes, "yes", false, "Confirm the move")
	cmd.Flags().BoolVar(&flags.noWait, "no-wait", false, "Return when the move is accepted")
	cmd.AddCommand(
		newComputerMoveStatusCommand(deps),
		newComputerMoveListCommand(deps),
		newComputerMoveCancelCommand(deps),
		newComputerMoveConfirmCommand(deps),
		newComputerMoveDismissCommand(deps),
	)
	configureProfileIndependentFlag(cmd, "this command selects the destination profile with --target-profile")
	for _, child := range cmd.Commands() {
		configureProfileIndependentFlag(child, "this command operates on a move across profiles")
	}
	return cmd
}

func runMoveToComputer(cmd *cobra.Command, deps commandDeps, sessionID string, flags moveComputerFlags) error {
	if strings.TrimSpace(flags.target) == "" {
		return withCommandExitCode(2, cliErrorf("--to is required"))
	}
	source := localComputer
	if deps.computerTarget != nil {
		if selected, ok := deps.computerTarget(); ok {
			source = selected
		}
		deps.computerTarget = nil
	}
	client, err := moveClient(deps)
	if err != nil {
		return withCommandExitCode(2, err)
	}
	ctx := cmd.Context()
	request := contract.StartComputerMoveRequest{
		Source: contract.ComputerMoveSourceInput{Computer: source, SessionID: sessionID},
		Target: contract.ComputerMoveTargetInput{
			Computer: flags.target,
			Profile:  flags.profile,
		},
		Message:    flags.message,
		AddProject: flags.addProject,
	}
	preflight, err := client.PreflightComputerMove(ctx, request)
	if err != nil {
		return withCommandExitCode(2, err)
	}
	if err := bindComputerMovePreflight(&request, &preflight, flags.addProject); err != nil {
		return withCommandExitCode(2, err)
	}
	if err := confirmComputerMove(cmd, preflight, flags.yes); err != nil {
		return err
	}
	for _, writer := range preflight.Writers {
		request.ConfirmedWriters = append(request.ConfirmedWriters, writer.ID)
	}
	request.IdempotencyKey = ulid.Make().String()
	move, err := client.StartComputerMove(ctx, request)
	if err != nil {
		return withCommandExitCode(2, err)
	}
	if flags.noWait {
		return writeCommandOutput(cmd, outputBundle{jsonValue: move, human: func() (string, error) {
			return move.MoveID + "  " + humanLabel(move.Phase), nil
		}})
	}
	return waitForComputerMove(cmd, client, move.MoveID)
}

func bindComputerMovePreflight(
	request *contract.StartComputerMoveRequest,
	preflight *contract.ComputerMovePreflightResponse,
	allowAddProject bool,
) error {
	if len(preflight.Targets) > 0 {
		target := preflight.Targets[0]
		if target.Profile != nil {
			request.Target.Profile = target.Profile.ID
		}
		if target.Refusal != nil && target.Refusal.Code == "move_branch_held_by_retained_worktree" &&
			target.ReleasePreview != nil {
			preview := target.ReleasePreview
			request.ReleaseRetained = &contract.ComputerMoveReleaseInput{
				WorktreeID:    preview.WorktreeID,
				PreviewDigest: preview.PreviewDigest,
			}
			preflight.Eligible = true
		}
	}
	if !preflight.Eligible {
		refusal := preflight.Refusal
		if refusal == nil && len(preflight.Targets) > 0 {
			refusal = preflight.Targets[0].Refusal
		}
		if !allowAddProject || refusal == nil || !refusal.CanAddProject {
			return cliMoveError(refusal)
		}
	}
	return nil
}

func confirmComputerMove(cmd *cobra.Command, result contract.ComputerMovePreflightResponse, yes bool) error {
	if len(result.Targets) == 0 {
		return withCommandExitCode(2, cliErrorf("preflight did not return the target computer"))
	}
	target := result.Targets[0]
	out := cmd.ErrOrStderr()
	if target.Project != nil && target.Profile != nil {
		fmt.Fprintf(
			out,
			commandLabel(cmd, "Target    %s · profile %s · %s\n"),
			target.ComputerName,
			target.Profile.Name,
			target.Project.Path,
		)
	}
	if target.Refusal != nil && target.Refusal.CanAddProject {
		fmt.Fprintf(out, commandLabel(cmd, "Clone     %s on %s\n"), target.Refusal.OriginURL, target.ComputerName)
		if target.Profile != nil {
			fmt.Fprintf(out, commandLabel(cmd, "Profile   %s\n"), target.Profile.Name)
		}
	}
	for _, writer := range result.Writers {
		fmt.Fprintf(out, commandLabel(cmd, "Stops     %s · %s\n"), writer.Name, writer.Command)
	}
	if capture := result.Capture; capture != nil && capture.IgnoredEntries > 0 {
		printMoveIgnoredWarning(cmd, capture, result.SourceName)
	}
	action := commandLabel(cmd, "Move")
	if target.ReleasePreview != nil {
		printReleaseCheckoutPreview(out, *target.ReleasePreview, localizedCommand(cmd))
		action = commandLabel(cmd, "Release worktree and move")
	}
	if yes {
		return nil
	}
	if target.Refusal != nil && target.Refusal.CanAddProject {
		action = commandLabel(cmd, "Add project and move")
	}
	fmt.Fprintf(out, commandLabel(cmd, "%s %q to %s? [y/N] "), action, result.Title, target.ComputerName)
	return readMoveConfirmation(cmd, cmd.InOrStdin(), commandLabel(cmd, "move canceled"))
}

func readMoveConfirmation(cmd *cobra.Command, input io.Reader, canceled string) error {
	answer, err := readPromptLine(cmd.Context(), input, cmd.ErrOrStderr(), "read move confirmation")
	if err != nil {
		return err
	}
	return moveConfirmation(answer, canceled)
}

func moveConfirmation(answer, canceled string) error {
	if promptYes(strings.ToLower(strings.TrimSpace(answer))) {
		return nil
	}
	return withCommandExitCode(3, &cliContextError{label: canceled})
}

func moveIgnoredSize(bytes int64) string {
	units := [...]string{"B", "KB", "MB", "GB", "TB", "PB", "EB"}
	size, unit := float64(bytes), 0
	for size >= 1024 && unit < len(units)-1 {
		size /= 1024
		unit++
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", size), ".0") + " " + units[unit]
}

func waitForComputerMove(cmd *cobra.Command, client computerMoveClient, id string) error {
	ctx := cmd.Context()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	fmt.Fprintf(
		cmd.ErrOrStderr(),
		commandLabel(
			cmd,
			"Waiting… (Ctrl-C leaves the move running. Cancel it with: compozy session move-to-computer cancel %s)\n",
		),
		id,
	)
	var writersRevision int64
	for {
		result, err := client.GetComputerMove(ctx, id)
		if err != nil {
			return withCommandExitCode(1, err)
		}
		switch result.Phase {
		case statusOTelPending:
			if result.Writers != nil && result.Writers.Revision != writersRevision {
				writersRevision = result.Writers.Revision
				fmt.Fprintf(
					cmd.ErrOrStderr(),
					commandLabel(cmd, "Review the updated writers: compozy session move-to-computer confirm %s\n"),
					id,
				)
			}
		case movePhaseMoved:
			if result.SourceWorktree == nil || result.SourceWorktree.Disposition != "pending" {
				return writeCommandOutput(cmd, computerMoveStatusBundle(&result))
			}
		case "aborted":
			if err := writeCommandOutput(cmd, computerMoveStatusBundle(&result)); err != nil {
				return err
			}
			if result.Error != nil &&
				(result.Error.Code == "move_aborted" || result.Error.Code == remoteproto.MoveCanceledByInputCode) {
				return withCommandExitCode(3, cliMoveError(result.Error))
			}
			return withCommandExitCode(1, cliMoveError(result.Error))
		}
		select {
		case <-ctx.Done():
			return withCommandExitCode(1, ctx.Err())
		case <-tick.C:
		}
	}
}

func cliMoveError(refusal *contract.ComputerMoveRefusal) error {
	if refusal == nil {
		return cliErrorf("the session move did not succeed")
	}
	return &daemonAPIError{statusCode: http.StatusConflict,
		payload: contract.ErrorPayload{Code: refusal.Code, Error: refusal.Message}}
}

func computerMoveStatusBundle(move *contract.ComputerMoveStatusResponse) outputBundle {
	return outputBundle{jsonValue: move, human: func() (string, error) {
		line := fmt.Sprintf("%s  %s → %s  %s", move.MoveID, cmp.Or(move.Source.ComputerName, move.Source.ComputerID),
			cmp.Or(move.Target.ComputerName, move.Target.ComputerID), humanLabel(move.Phase))
		switch move.Phase {
		case "moved":
			line += fmt.Sprintf(
				humanLabel("\nOpen it: compozy session attach %s --computer %s"),
				move.Target.SessionID,
				move.Target.ComputerID,
			)
		case "pending":
			if move.PendingReason == "writers_changed" {
				line += humanLabel(
					"\nReview the updated writers: compozy session move-to-computer confirm ",
				) + move.MoveID
			} else {
				line += humanLabel("\nWaiting for the current turn and queued input.")
			}
		case "committed":
			if !move.NextAttemptAt.IsZero() {
				line += fmt.Sprintf(
					humanLabel("\nWaiting for %s to start the session (last attempt %s, next %s)"),
					move.Target.ComputerName,
					move.LastAttemptAt.Local().Format("15:04:05"),
					move.NextAttemptAt.Local().Format("15:04:05"),
				)
			}
		}
		return line, nil
	}}
}

func newComputerMoveStatusCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{Use: "status <move-id>", Short: "Read a computer move's status", Args: cobra.ExactArgs(1),
		Long: moveStatusLong, Example: moveStatusExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := moveClient(deps)
			if err != nil {
				return err
			}
			move, err := client.GetComputerMove(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, computerMoveStatusBundle(&move))
		}}
}

func newComputerMoveListCommand(deps commandDeps) *cobra.Command {
	var open bool
	cmd := &cobra.Command{Use: agentListKey, Short: "List computer moves", Args: cobra.NoArgs,
		Long: moveListLong, Example: moveListExample,
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := moveClient(deps)
			if err != nil {
				return err
			}
			result, err := client.ListComputerMoves(cmd.Context(), open)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, outputBundle{jsonValue: result, human: func() (string, error) {
				var lines []string
				for i := range result.Moves {
					move := &result.Moves[i]
					lines = append(lines, fmt.Sprintf(
						humanLabel("%s  %s → %s  %s  controller: %s"),
						move.MoveID,
						move.Source.ComputerName,
						move.Target.ComputerName,
						humanLabel(move.Phase),
						move.Controller,
					))
				}
				return strings.Join(lines, "\n"), nil
			}})
		}}
	cmd.Flags().BoolVar(&open, "open", false, "List open moves across reachable computers")
	return cmd
}

func newComputerMoveCancelCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:     "cancel <move-id>",
		Short:   "Cancel a move before it is committed",
		Args:    cobra.ExactArgs(1),
		Long:    moveCancelLong,
		Example: moveCancelExample,
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := moveClient(deps)
			if err != nil {
				return err
			}
			result, err := client.CancelComputerMove(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return writeCommandOutput(
				cmd,
				outputBundle{
					jsonValue: result,
					human: func() (string, error) {
						return humanLabel("Move canceled. The session stays on its source computer."), nil
					},
				},
			)
		},
	}
}
