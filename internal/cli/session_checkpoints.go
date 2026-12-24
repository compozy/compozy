package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	shellquote "github.com/kballard/go-shellquote"
	"github.com/spf13/cobra"
)

type sessionCheckpointClient interface {
	ListSessionCheckpoints(context.Context, string, string, string, int) (contract.SessionCheckpointsResponse, error)
	PreviewSessionRewind(
		context.Context,
		string,
		contract.SessionRewindPreviewRequest,
	) (contract.SessionRewindPreviewResponse, error)
	RecoverCheckoutRewind(
		context.Context,
		string,
		contract.CheckoutRewindRecoverRequest,
	) (contract.CheckoutRewindRecoverResponse, error)
}

func (c *daemonClient) ListSessionCheckpoints(
	ctx context.Context,
	id, query, cursor string,
	limit int,
) (contract.SessionCheckpointsResponse, error) {
	var result contract.SessionCheckpointsResponse
	path, err := c.sessionScopedPath(ctx, id, "/checkpoints")
	if err != nil {
		return result, err
	}
	values := url.Values{listLimitField: {strconv.Itoa(limit)}}
	if query != "" {
		values.Set("q", query)
	}
	if cursor != "" {
		values.Set(cliCursorKey, cursor)
	}
	err = c.doJSON(ctx, http.MethodGet, path, values, nil, &result)
	return result, err
}

func (c *daemonClient) PreviewSessionRewind(
	ctx context.Context,
	id string,
	req contract.SessionRewindPreviewRequest,
) (contract.SessionRewindPreviewResponse, error) {
	var result contract.SessionRewindPreviewResponse
	path, err := c.sessionScopedPath(ctx, id, "/rewind/preview")
	if err != nil {
		return result, err
	}
	err = c.doJSON(ctx, http.MethodPost, path, nil, req, &result)
	return result, err
}

func (c *daemonClient) RecoverCheckoutRewind(
	ctx context.Context,
	workspace string,
	req contract.CheckoutRewindRecoverRequest,
) (contract.CheckoutRewindRecoverResponse, error) {
	var result contract.CheckoutRewindRecoverResponse
	id, err := requirePathValue("workspace_id", workspace)
	if err != nil {
		return result, err
	}
	path := "/api/workspaces/" + url.PathEscape(id) + "/checkpoints/recover"
	err = c.doJSON(ctx, http.MethodPost, path, nil, req, &result)
	return result, err
}

func checkpointClient(deps commandDeps) (sessionCheckpointClient, error) {
	client, err := clientFromDeps(deps)
	if err != nil {
		return nil, err
	}
	checkpoints, ok := client.(sessionCheckpointClient)
	if !ok {
		return nil, cliErrorf("cli: session checkpoints are unavailable")
	}
	return checkpoints, nil
}

func validateCheckpointOutput(cmd *cobra.Command) error {
	mode, err := resolveOutputFormat(cmd)
	if err != nil {
		return err
	}
	if mode == OutputJSONL {
		return withCommandExitCode(65, cliErrorf("cli: use human, json or toon output for checkpoints and rewind"))
	}
	return nil
}

func newSessionCheckpointsCommand(deps commandDeps) *cobra.Command {
	var query, cursor string
	var limit int
	cmd := &cobra.Command{
		Use:   "checkpoints <session-id>",
		Short: "List user messages that can serve as rewind targets",
		Args:  exactOneNonBlankArg(),
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			if limit < 1 || limit > 200 {
				return withCommandExitCode(65, cliErrorf("cli: --limit must be between 1 and 200"))
			}
			return validateCheckpointOutput(cmd)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := checkpointClient(deps)
			if err != nil {
				return err
			}
			page, err := client.ListSessionCheckpoints(cmd.Context(), args[0], query, cursor, limit)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, sessionCheckpointBundle(page))
		},
	}
	cmd.Flags().StringVar(&query, "query", "", "Search the full prompt before pagination")
	cmd.Flags().IntVar(&limit, listLimitField, 50, "Maximum number of checkpoints (1 to 200)")
	cmd.Flags().StringVar(&cursor, cliCursorKey, "", "Next cursor from the previous page")
	cmd.AddCommand(newCheckpointRecoverCommand(deps))
	return cmd
}

func newCheckpointRecoverCommand(deps commandDeps) *cobra.Command {
	var workspace string
	var req contract.CheckoutRewindRecoverRequest
	cmd := &cobra.Command{
		Use:   "recover",
		Short: "Release the restore block after you inspect the checkout and the safety ref",
		Args:  cobra.NoArgs,
		PreRunE: func(cmd *cobra.Command, _ []string) error {
			if strings.TrimSpace(workspace) == "" || !filepath.IsAbs(req.CheckoutRoot) ||
				!req.Acknowledge || strings.TrimSpace(req.RecoveryToken) == "" {
				return withCommandExitCode(
					65,
					cliErrorf(
						"cli: specify --workspace, an absolute --checkout-root, --recovery-token and --acknowledge",
					),
				)
			}
			return validateCheckpointOutput(cmd)
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			client, err := checkpointClient(deps)
			if err != nil {
				return err
			}
			result, err := client.RecoverCheckoutRewind(cmd.Context(), workspace, req)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, outputBundle{jsonValue: result, human: func() (string, error) {
				return renderHumanSection(
					"Checkout Recovery",
					[]keyValue{
						{Label: "Checkout", Value: result.CheckoutRoot},
						{Label: "Acknowledged records", Value: OutputHuman.count(result.AcknowledgedRecords)},
						{Label: "Acknowledged recovery IDs", Value: strings.Join(result.AcknowledgedRecoveryIDs, ", ")},
						{Label: "Released refs", Value: OutputHuman.count(result.UnpinnedRefs)},
						{Label: "Refs pending cleanup", Value: OutputHuman.count(result.PendingCleanupRefs)},
					},
				), nil
			}, toon: func() (string, error) {
				return renderToonObject(
					"checkout_recovery",
					[]string{
						"recovered",
						"checkout_root",
						"unpinned_refs",
						"acknowledged_records",
						"acknowledged_recovery_ids",
						"pending_cleanup_refs",
					},
					[]string{
						strconv.FormatBool(result.Recovered),
						result.CheckoutRoot,
						strconv.Itoa(result.UnpinnedRefs),
						strconv.Itoa(result.AcknowledgedRecords),
						strings.Join(result.AcknowledgedRecoveryIDs, ","),
						strconv.Itoa(result.PendingCleanupRefs),
					},
				), nil
			}})
		},
	}
	cmd.Flags().StringVar(&workspace, workspaceSkillSource, "", "Workspace ID")
	cmd.Flags().StringVar(&req.CheckoutRoot, "checkout-root", "", "Absolute path of the affected checkout")
	cmd.Flags().
		StringVar(&req.RecoveryToken, "recovery-token", "", "Recovery token from the inspected preview or error")
	cmd.Flags().
		BoolVar(&req.Acknowledge, "acknowledge", false, "Confirm that you inspected the checkout and the safety ref")
	return cmd
}

func checkpointRecoveryHint(root, token string, format OutputFormat) string {
	if root == "" || token == "" {
		return ""
	}
	return format.label("\nInspect the checkout and its safety refs. Use the same workspace and profile.\n") +
		"compozy session checkpoints recover --workspace WORKSPACE_ID " +
		shellquote.Join("--checkout-root", root, "--recovery-token", token, "--acknowledge")
}

func checkpointErrorHint(payload contract.ErrorPayload) string {
	switch payload.Code {
	case "rewind_recovery_incomplete", "rewind_plan_changed":
		return checkpointRecoveryHint(
			payload.Details["recovery_checkout_root"],
			payload.Details["recovery_token"],
			OutputToon,
		)
	default:
		return ""
	}
}

func checkpointPrompt(text string, n int64, format OutputFormat) string {
	if text != "" || n == 0 {
		return text
	}
	if n == 1 {
		return format.label("[1 attachment]")
	}
	return fmt.Sprintf(format.label("[%s attachments]"), format.number(n))
}

func checkpointAge(when time.Time) string {
	elapsed := time.Since(when)
	switch {
	case when.IsZero():
		return "-"
	case elapsed < time.Minute:
		return humanLabel("now")
	case elapsed < time.Hour:
		return fmt.Sprintf(humanLabel("%dm ago"), elapsed/time.Minute)
	case elapsed < 24*time.Hour:
		return fmt.Sprintf(humanLabel("%dh ago"), elapsed/time.Hour)
	default:
		if usePortuguese() {
			return when.Format("02/01/2006")
		}
		return when.Format(time.DateOnly)
	}
}

func checkpointFileSummary(row contract.SessionCheckpoint) string {
	if row.FileState != "ready" {
		return humanLabel(row.FileState)
	}
	if row.FilesChanged == 0 {
		return humanLabel("0 files")
	}
	unit := cliFilesKey
	if row.FilesChanged == 1 {
		unit = "file"
	}
	return fmt.Sprintf(
		"%s %s (+%s -%s)",
		humanNumber(row.FilesChanged),
		humanLabel(unit),
		humanNumber(row.Insertions),
		humanNumber(row.Deletions),
	)
}

func sessionCheckpointBundle(page contract.SessionCheckpointsResponse) outputBundle {
	return outputBundle{jsonValue: page, human: func() (string, error) {
		rows := make([][]string, 0, len(page.Checkpoints))
		for _, cp := range page.Checkpoints {
			prompt := checkpointPrompt(cp.PromptPreview, cp.AttachmentCount, OutputHuman)
			rows = append(
				rows,
				[]string{
					strconv.FormatInt(cp.CheckpointIndex, 10),
					cp.MessageID,
					checkpointAge(cp.CreatedAt),
					checkpointFileSummary(cp),
					strings.Join(strings.Fields(prompt), " "),
				},
			)
		}
		out := renderHumanTable(
			humanLabel("Session Checkpoints (")+page.SessionID+")",
			[]string{"#", "MESSAGE ID", "WHEN", "FILES", "PROMPT"},
			rows,
		)
		if page.NextCursor != "" {
			out += humanLabel("\nNext cursor: ") + page.NextCursor
		}
		return out, nil
	}, toon: func() (string, error) {
		rows := make([][]string, 0, len(page.Checkpoints))
		for _, cp := range page.Checkpoints {
			rows = append(
				rows,
				[]string{
					strconv.FormatInt(cp.CheckpointIndex, 10),
					cp.MessageID,
					cp.CreatedAt.Format(time.RFC3339),
					cp.FileState,
					strconv.FormatInt(
						cp.FilesChanged,
						10,
					),
					strconv.FormatInt(cp.Insertions, 10),
					strconv.FormatInt(cp.Deletions, 10),
					cp.PromptPreview,
					strconv.FormatInt(cp.AttachmentCount, 10),
				},
			)
		}
		return renderToonObject(
			"session",
			[]string{automationSessionIDKey, "next_cursor"},
			[]string{page.SessionID, page.NextCursor},
		) + "\n" +
			renderToonArray(
				"checkpoints",
				[]string{
					"checkpoint_index",
					cliOutputMessageIDKey,
					automationCreatedAtKey,
					"file_state",
					"files_changed",
					cliInsertionsKey,
					cliDeletionsKey,
					"prompt_preview",
					"attachment_count",
				},
				rows,
			), nil
	}}
}
