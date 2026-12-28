package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

type sessionSeenClient interface {
	MarkSessionSeenWithOptions(context.Context, string, contract.SessionMarkSeenRequest) (SessionRecord, error)
	MarkSessionsSeen(
		context.Context,
		contract.SessionMarkSeenBatchRequest,
	) (contract.SessionMarkSeenBatchResponse, error)
}

func newSessionMarkSeenCommand(deps commandDeps) *cobra.Command {
	var req contract.SessionMarkSeenBatchRequest
	cmd := &cobra.Command{
		Use:   "mark-seen [id...]",
		Short: "Mark a session's Needs you as seen",
		Long: "Mark the current occurrence as seen. " +
			"Select up to 500 sessions, one family, one workspace or all workspaces. " +
			"Pending requests require --acknowledge-blockers.",
		Example: `  # Clear the Needs you of a session you already looked at
  compozy session mark-seen sess-123
  compozy session mark-seen --root sess-123 --acknowledge-blockers --dry-run`,
		Args: func(cmd *cobra.Command, args []string) error {
			return validateMarkSeenScope(cmd, args, &req)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			base, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			client, ok := base.(sessionSeenClient)
			ctx := cmd.Context()
			if len(args) == 1 && !req.DryRun {
				var record SessionRecord
				switch {
				case !req.AcknowledgeBlockers:
					record, err = base.MarkSessionSeen(ctx, args[0])
				case ok:
					record, err = client.MarkSessionSeenWithOptions(
						ctx,
						args[0],
						contract.SessionMarkSeenRequest{AcknowledgeBlockers: true},
					)
				default:
					return errors.New(commandLabel(cmd, "Session acknowledgement is unavailable."))
				}
				if err != nil {
					return err
				}
				return writeCommandOutput(cmd, sessionBundle(&record, deps.now))
			}
			if !ok {
				return errors.New(commandLabel(cmd, "Session acknowledgement is unavailable."))
			}
			if len(args) > 0 {
				req.SessionIDs = args
			}
			result, err := client.MarkSessionsSeen(ctx, req)
			if err != nil {
				return err
			}
			if err := writeCommandOutput(cmd, seenBatchBundle(result)); err != nil {
				return err
			}
			if len(result.Failures) > 0 {
				return withCommandExitCode(
					1,
					errors.New(commandLabel(cmd, "Some sessions could not be marked as seen.")),
				)
			}
			return nil
		},
	}
	cmd.Flags().
		BoolVar(&req.AcknowledgeBlockers, "acknowledge-blockers", false, "Silence pending requests without answering them")
	cmd.Flags().BoolVar(&req.DryRun, archiveDryRunFlagName, false, "Preview the counts without changes")
	cmd.Flags().StringVar(&req.RootSessionID, "root", "", "Select a session and all its descendants")
	cmd.Flags().StringVar(&req.WorkspaceID, workspaceFlagName, "", "Select one workspace by ID, name or path")
	cmd.Flags().
		BoolVar(&req.AllWorkspaces, allWorkspacesFlagName, false, "Select all workspaces in the current profile")
	return cmd
}

func validateMarkSeenScope(cmd *cobra.Command, args []string, req *contract.SessionMarkSeenBatchRequest) error {
	count := 0
	for _, set := range []bool{
		len(args) > 0,
		strings.TrimSpace(req.WorkspaceID) != "",
		strings.TrimSpace(req.RootSessionID) != "",
		req.AllWorkspaces,
	} {
		if set {
			count++
		}
	}
	if count != 1 || len(args) > 500 {
		return newCLIUsageError(commandLabel(cmd, "Select 1 to 500 session IDs or one scope flag."))
	}
	for _, id := range args {
		if strings.TrimSpace(id) == "" {
			return newCLIUsageError(commandLabel(cmd, "Session IDs cannot be empty."))
		}
	}
	return nil
}

func seenBatchBundle(r contract.SessionMarkSeenBatchResponse) outputBundle {
	return outputBundle{
		jsonValue: r,
		human: func() (string, error) {
			label := "Marked %d sessions as seen. %d still need action. %d unchanged. %d skipped."
			if r.DryRun {
				label = "Would mark %d sessions as seen. %d still need action. %d unchanged. %d skipped."
			}
			return fmt.Sprintf(humanLabel(label), r.Marked, r.Acknowledged, r.Unchanged, r.Skipped), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"mark_seen",
				[]string{"dry_run", "matched", "marked", "acknowledged", cliUnchangedKey, cliSkippedKey},
				[]string{
					strconv.FormatBool(
						r.DryRun,
					),
					strconv.Itoa(r.Matched),
					strconv.Itoa(r.Marked),
					strconv.Itoa(r.Acknowledged),
					strconv.Itoa(r.Unchanged),
					strconv.Itoa(r.Skipped),
				},
			), nil
		},
	}
}

func (c *daemonClient) MarkSessionSeen(ctx context.Context, id string) (SessionRecord, error) {
	return c.MarkSessionSeenWithOptions(ctx, id, contract.SessionMarkSeenRequest{})
}

func (c *daemonClient) MarkSessionSeenWithOptions(
	ctx context.Context,
	id string,
	request contract.SessionMarkSeenRequest,
) (SessionRecord, error) {
	var response contract.SessionResponse
	path, err := c.sessionScopedPath(ctx, id, "/mark-seen")
	if err != nil {
		return SessionRecord{}, err
	}
	var body any
	if request.AcknowledgeBlockers {
		body = request
	}
	if err := c.doJSON(ctx, http.MethodPost, path, nil, body, &response); err != nil {
		return SessionRecord{}, err
	}
	return response.Session, nil
}

func (c *daemonClient) MarkSessionsSeen(
	ctx context.Context,
	req contract.SessionMarkSeenBatchRequest,
) (contract.SessionMarkSeenBatchResponse, error) {
	var response contract.SessionMarkSeenBatchResponse
	err := c.doJSON(ctx, http.MethodPost, "/api/sessions/mark-seen", nil, req, &response)
	return response, err
}
