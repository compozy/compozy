package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const subagentIDKey = "subagent_id"

func newSessionSubagentsCommand(deps commandDeps) *cobra.Command {
	query := SubagentListQuery{}
	cmd := &cobra.Command{
		Use: "subagents <session-id>", Short: "List a session's subagents", Args: exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			if query.Limit < 1 || query.Limit > 200 {
				return cliErrorf("cli: --limit must be between 1 and 200")
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			subagents, ok := client.(sessionSubagentsClient)
			if !ok {
				return cliErrorf("cli: subagents are unavailable")
			}
			result, err := subagents.ListSessionSubagents(cmd.Context(), strings.TrimSpace(args[0]), query)
			if err != nil {
				return err
			}
			return writeCommandOutput(
				cmd,
				subagentOutput(result, func() (string, error) { return subagentTable(result, deps.now()) }),
			)
		},
	}
	cmd.PersistentFlags().
		String(workspaceSkillSource, "", "Override workspace (ID, name, or path); fast path for show/cancel/delete "+
			"that avoids searching across workspaces")
	cmd.Flags().StringVar(&query.Archived, "archived", "", "Filter by archive state (exclude, include, or only)")
	cmd.Flags().StringVar(&query.Origin, "origin", "", "Filter by delegated or provider_native origin")
	cmd.Flags().StringVar(&query.Status, automationStatusKey, "", "Filter by comma-separated statuses")
	cmd.Flags().IntVar(&query.Limit, "limit", 50, "Subagents per page (1-200)")
	cmd.Flags().StringVar(&query.Cursor, "cursor", "", "Continue from an opaque next_cursor")
	cmd.AddCommand(
		newSubagentShowCommand(deps),
		newSubagentCancelCommand(deps),
		newSubagentDeleteCommand(deps),
		newSubagentArchiveCommand(deps, true),
		newSubagentArchiveCommand(deps, false),
		newSubagentRenameCommand(deps),
	)
	return cmd
}

func newSubagentShowCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use: "show <subagent-id>", Short: "Show a subagent and its result", Args: exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, workspaceID, err := subagentCommandClient(cmd, deps)
			if err != nil {
				return err
			}
			row, err := client.GetSubagent(cmd.Context(), workspaceID, strings.TrimSpace(args[0]))
			if err != nil {
				return err
			}
			return writeCommandOutput(
				cmd,
				subagentOutput(row, func() (string, error) { return subagentDetails(&row, deps.now()), nil }),
			)
		},
	}
}

type subagentCommandAction func(
	ctx context.Context, client sessionSubagentsClient, id string, row *contract.SubagentPayload,
) (any, string, error)

func newSubagentCancelCommand(deps commandDeps) *cobra.Command {
	var reason string
	cmd := newSubagentBatchCommand(
		deps,
		"cancel",
		"Cancel delegated subagents",
		func(
			ctx context.Context, client sessionSubagentsClient, id string, row *contract.SubagentPayload,
		) (any, string, error) {
			result, err := client.CancelSubagent(ctx, row.WorkspaceID, id, reason)
			if err != nil {
				return nil, "", err
			}
			if result.Status != "cancel_requested" {
				return result, fmt.Sprintf(
					humanLabel("Subagent %s (%s) is %s.\n"),
					id,
					row.Title,
					humanSubagentState(result.Status),
				), nil
			}
			return result, fmt.Sprintf(humanLabel("Cancel requested for %s (%s).\n"), id, row.Title), nil
		},
	)
	cmd.Flags().StringVar(&reason, "reason", "", "Reason for cancellation")
	return cmd
}

func newSubagentDeleteCommand(deps commandDeps) *cobra.Command {
	flags := processPolicyFlags{}
	var withChildren bool
	cmd := newSubagentBatchCommand(
		deps,
		"delete",
		"Permanently delete subagents and their child sessions",
		func(
			ctx context.Context, client sessionSubagentsClient, id string, row *contract.SubagentPayload,
		) (any, string, error) {
			if err := client.DeleteSubagent(ctx, row.WorkspaceID, id, withChildren, flags.policy()); err != nil {
				return nil, "", err
			}
			if row.ChildSessionID != nil {
				return *row, fmt.Sprintf(humanLabel("Deleted subagent %s (%s) and child session %s.\n"),
					id, row.Title, *row.ChildSessionID), nil
			}
			return *row, fmt.Sprintf(humanLabel("Deleted subagent %s (%s).\n"), id, row.Title), nil
		},
	)
	flags.bind(cmd)
	cmd.Flags().
		BoolVar(&withChildren, "with-children", false, "Also delete descendants of the subagent's child session")
	return cmd
}

func newSubagentArchiveCommand(deps commandDeps, archive bool) *cobra.Command {
	action, summary, past := "unarchive", "Restore archived subagents", "Restored"
	if archive {
		action, summary, past = "archive", "Archive settled subagents", "Archived"
	}
	return newSubagentBatchCommand(
		deps,
		action,
		summary,
		func(
			ctx context.Context, client sessionSubagentsClient, id string, row *contract.SubagentPayload,
		) (any, string, error) {
			result, err := client.SetSubagentArchived(ctx, row.WorkspaceID, id, archive)
			return result, fmt.Sprintf(humanLabel(past+" subagent %s (%s).\n"), id, result.Title), err
		},
	)
}

func newSubagentRenameCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use: "rename <subagent-id> <title>", Short: "Rename a delegated subagent", Args: exactTwoNonBlankArgs(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, workspaceID, err := subagentCommandClient(cmd, deps)
			if err != nil {
				return err
			}
			id := strings.TrimSpace(args[0])
			row, err := client.GetSubagent(cmd.Context(), workspaceID, id)
			if err != nil {
				return err
			}
			result, err := client.RenameSubagent(cmd.Context(), row.WorkspaceID, id, args[1])
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, subagentOutput(result, func() (string, error) {
				return fmt.Sprintf(humanLabel("Renamed subagent %s to %s.\n"), id, result.Title), nil
			}))
		},
	}
}

type subagentCommandReceipt struct {
	SubagentID string `json:"subagent_id"`
	Result     any    `json:"result,omitempty"`
	Error      string `json:"error,omitempty"`
}

func newSubagentBatchCommand(deps commandDeps, verb, short string, action subagentCommandAction) *cobra.Command {
	return &cobra.Command{
		Use: verb + " <subagent-id> [<subagent-id>...]", Short: short, Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, workspaceID, err := subagentCommandClient(cmd, deps)
			if err != nil {
				return err
			}
			return runSubagentBatch(cmd, client, workspaceID, args, action)
		},
	}
}

func runSubagentBatch(
	cmd *cobra.Command, client sessionSubagentsClient, workspaceID string, args []string, action subagentCommandAction,
) error {
	var human strings.Builder
	var failures []error
	receipts := make([]subagentCommandReceipt, 0, len(args))
	for _, arg := range args {
		id := strings.TrimSpace(arg)
		receipt := subagentCommandReceipt{SubagentID: id}
		result, message, err := executeSubagentCommand(cmd.Context(), client, workspaceID, id, action)
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", id, err))
			receipt.Error = err.Error()
			human.WriteString(id + ": " + receipt.Error + "\n")
		} else {
			receipt.Result = result
			human.WriteString(message)
		}
		receipts = append(receipts, receipt)
	}

	render := func() (string, error) { return human.String(), nil }
	if len(receipts) == 1 && len(failures) == 0 {
		return writeCommandOutput(cmd, subagentOutput(receipts[0].Result, render))
	}
	bundle := subagentOutput(receipts, render)
	bundle.jsonl = func(cmd *cobra.Command) error {
		for _, receipt := range receipts {
			if err := writeJSONLineWithoutWorkspaceResolution(cmd, receipt); err != nil {
				return err
			}
		}
		return nil
	}
	return errors.Join(writeCommandOutput(cmd, bundle), errors.Join(failures...))
}

func executeSubagentCommand(
	ctx context.Context, client sessionSubagentsClient, workspaceID, id string, action subagentCommandAction,
) (any, string, error) {
	if id == "" {
		return nil, "", cliErrorf("subagent ID is required")
	}
	row, err := client.GetSubagent(ctx, workspaceID, id)
	if err != nil {
		return nil, "", err
	}
	return action(ctx, client, id, &row)
}

func subagentCommandClient(cmd *cobra.Command, deps commandDeps) (sessionSubagentsClient, string, error) {
	client, err := clientFromDeps(deps)
	if err != nil {
		return nil, "", err
	}
	subagents, ok := client.(sessionSubagentsClient)
	if !ok {
		return nil, "", cliErrorf("cli: subagents are unavailable")
	}
	workspaceID, err := resolveWorkspaceFlagOverride(cmd, deps, client, false)
	return subagents, workspaceID, err
}

func subagentOutput(value any, human func() (string, error)) outputBundle {
	return outputBundle{jsonValue: value, human: human,
		json:  func(cmd *cobra.Command) error { return writeJSONLineWithoutWorkspaceResolution(cmd, value) },
		jsonl: func(cmd *cobra.Command) error { return writeJSONLineWithoutWorkspaceResolution(cmd, value) },
		toon:  func() (string, error) { return subagentToon(value), nil },
	}
}

func humanSubagentState(state string) string {
	return humanState("subagent.", state)
}

func subagentTable(page contract.SubagentListPayload, now time.Time) (string, error) {
	var output strings.Builder
	writer := tabwriter.NewWriter(&output, 0, 4, 2, ' ', 0)
	if _, err := fmt.Fprintln(writer, humanLabel("ID\tTITLE\tRUNTIME\tSTATUS\tELAPSED")); err != nil {
		return "", err
	}
	for i := range page.Subagents {
		row := &page.Subagents[i]
		if _, err := fmt.Fprintf(
			writer,
			"%s\t%s\t%s/%s\t%s\t%s\n",
			row.SubagentID,
			row.Title,
			row.Runtime.Provider,
			row.Runtime.Model,
			humanSubagentState(row.Status),
			subagentElapsed(row, now),
		); err != nil {
			return "", err
		}
	}
	if err := writer.Flush(); err != nil {
		return "", err
	}
	return output.String(), nil
}

func subagentElapsed(row *contract.SubagentPayload, now time.Time) string {
	if row.StartedAt == nil {
		return "—"
	}
	end := now
	if row.SettledAt != nil {
		end = *row.SettledAt
	}
	seconds := max(0, int(end.Sub(*row.StartedAt).Seconds()))
	if seconds < 60 {
		return fmt.Sprintf("%ds", seconds)
	}
	if seconds >= 3600 {
		return fmt.Sprintf("%sh %02dm", OutputHuman.count(seconds/3600), seconds%3600/60)
	}
	return fmt.Sprintf("%dm %ds", seconds/60, seconds%60)
}

func subagentDetails(row *contract.SubagentPayload, now time.Time) string {
	child := "—"
	if row.ChildSessionID != nil {
		child = *row.ChildSessionID
		if row.ChildActivity != "" {
			child += " (" + humanSessionState(string(row.ChildActivity)) + ")"
		}
	}
	started := "—"
	if row.StartedAt != nil {
		started = row.StartedAt.Format(humanLabel(time.DateTime))
	}
	if row.SettledAt != nil {
		started += humanLabel(
			" · settled ",
		) + row.SettledAt.Format(
			humanLabel(time.DateTime),
		) + " (" + subagentElapsed(
			row,
			now,
		) + ")"
	}
	runtime := []string{}
	for _, value := range []string{
		row.Runtime.Provider, row.Runtime.Model, humanLabel(row.Runtime.ReasoningEffort), humanLabel(row.Runtime.Speed),
	} {
		if value != "" {
			runtime = append(runtime, value)
		}
	}
	output := fmt.Sprintf(
		humanLabel("Subagent      %s\nTitle         %s\nParent        %s (turn %s)\nChild         %s\n"+
			"Runtime       %s\nStatus        %s (%s) · %s\n"),
		row.SubagentID,
		row.Title,
		row.ParentSessionID,
		row.ParentTurnID,
		child,
		strings.Join(runtime, " · "),
		humanSubagentState(row.Status),
		humanLabel(strings.ReplaceAll(row.WorkState, "_", " ")),
		humanLabel(row.Delivery),
	)
	output += humanLabel("Isolation     ") + humanLabel(row.Isolation) + "\n"
	output += subagentWorktreeDetails(row.Worktree)
	if files := row.FileReturn; files != nil {
		count := humanLabel("1 file")
		if files.FilesTotal != 1 {
			count = fmt.Sprintf(humanLabel("%s files"), humanNumber(int64(files.FilesTotal)))
		}
		output += fmt.Sprintf(
			humanLabel("Files         %s · %s · %s\n"),
			humanState("subagent_files.", files.State), count, humanBytes(files.Bytes),
		)
		if files.Path != "" {
			output += humanLabel("Folder        ") + files.Path + "\n"
		}
		var skipped strings.Builder
		for _, skip := range files.Skipped {
			fmt.Fprintf(&skipped,
				humanLabel("Skipped       %s (%s)\n"),
				skip.Path,
				humanState("subagent_files.", skip.Reason),
			)
		}
		output += skipped.String()
		if files.ExpiresAt != nil {
			output += humanLabel("Retry until   ") + files.ExpiresAt.Local().Format(humanLabel(time.DateTime)) + "\n"
		}
	}
	output += humanLabel("Started       ") + started + "\n"
	if row.Result != nil {
		output += humanLabel("\nResult\n") + *row.Result + "\n"
	}
	if row.Error != nil {
		output += humanLabel("\nError\n") + *row.Error + "\n"
	}
	return output
}

func subagentWorktreeDetails(wt *contract.SubagentWorktreePayload) string {
	if wt == nil {
		return ""
	}
	var output string
	branch := wt.Branch
	if wt.BaseSHA != "" {
		branch += " ← " + wt.BaseSHA[:min(7, len(wt.BaseSHA))]
	}
	if wt.CommitsAhead != nil {
		branch += " · " + humanQuantity(int64(*wt.CommitsAhead), "1 ahead", "%s ahead")
	}
	if wt.DirtyFiles != nil {
		if *wt.DirtyFiles == 0 {
			branch += humanLabel(" · clean")
		} else {
			branch += " · " + humanQuantity(int64(*wt.DirtyFiles), "1 changed", "%s changed")
		}
	}
	output += fmt.Sprintf(humanLabel("Worktree      %s (%s)\nBranch        %s\n"), wt.Name, wt.ID, branch)
	if wt.PullRequest != nil {
		output += fmt.Sprintf(
			"Pull request  #%d %s · %s\n",
			wt.PullRequest.Number,
			humanLabel(wt.PullRequest.State),
			wt.PullRequest.URL,
		)
	} else if wt.PullRequestStatus != "" {
		output += humanLabel("Pull request  status ") + humanLabel(wt.PullRequestStatus) + "\n"
	}
	if wt.ObservedAt != nil {
		output += humanLabel("Observed      ") + wt.ObservedAt.Format(humanLabel(time.DateTime)) + "\n"
	}
	return output
}

func subagentToon(value any) string {
	switch row := value.(type) {
	case []subagentCommandReceipt:
		rows := make([][]string, 0, len(row))
		for _, receipt := range row {
			status := "ok"
			if receipt.Error != "" {
				status = observeLabelFailed
			} else {
				switch result := receipt.Result.(type) {
				case contract.SubagentCancelPayload:
					status = result.Status
				case contract.SubagentPayload:
					status = result.Status
				}
			}
			rows = append(rows, []string{receipt.SubagentID, status, receipt.Error})
		}
		return renderToonArray("subagents", []string{subagentIDKey, automationStatusKey, automationErrorKey}, rows)
	case contract.SubagentCancelPayload:
		return renderToonObject(
			"subagent",
			[]string{subagentIDKey, automationStatusKey},
			[]string{row.SubagentID, row.Status},
		)
	case contract.SubagentPayload:
		result := ""
		if row.Result != nil {
			result = *row.Result
		}
		if row.FileReturn != nil {
			return renderToonObject(
				"subagent",
				[]string{
					subagentIDKey,
					cliOutputTitleKey,
					automationStatusKey,
					clientResultKey,
					"file_return",
					cliPathKey,
				},
				[]string{row.SubagentID, row.Title, row.Status, result, row.FileReturn.State, row.FileReturn.Path},
			)
		}
		return renderToonObject(
			"subagent",
			[]string{subagentIDKey, cliOutputTitleKey, automationStatusKey, clientResultKey},
			[]string{row.SubagentID, row.Title, row.Status, result},
		)
	case contract.SubagentListPayload:
		rows := make([][]string, 0, len(row.Subagents))
		for i := range row.Subagents {
			item := &row.Subagents[i]
			rows = append(
				rows,
				[]string{item.SubagentID, item.Title, item.Runtime.Provider + "/" + item.Runtime.Model, item.Status},
			)
		}
		return renderToonArray("subagents", []string{subagentIDKey, "title", "runtime", automationStatusKey}, rows)
	}
	return ""
}
