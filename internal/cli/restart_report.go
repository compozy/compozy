package cli

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const (
	restartNeedsYouKey = "needs_you"
	restartCauseValue  = "Cause"
)

type restartReportClient interface {
	doJSON(context.Context, string, string, url.Values, any, any) error
}

func restartReportPath(id string) (string, error) {
	if !strings.HasPrefix(id, "rst-") || len(id) == 4 || strings.ContainsAny(id, "/\\") {
		return "", cliErrorf("Invalid restart ID.")
	}
	return contract.DaemonRestartsPath + "/" + url.PathEscape(id), nil
}

func newDaemonRestartsCommand(deps commandDeps) *cobra.Command {
	var limit int
	var cursor string
	cmd := &cobra.Command{
		Use:     "restarts [restart-id]",
		Short:   "List daemon restarts or show one report",
		Args:    cobra.MaximumNArgs(1),
		Example: "# Output example\ncompozy daemon restarts --limit 20\ncompozy daemon restarts rst-7d0e55",
		RunE: func(cmd *cobra.Command, args []string) error {
			if limit < 1 || limit > 50 || len(args) == 0 && cursor != "" {
				return cliErrorf("Use a limit from 1 to 50 and a cursor only with a restart ID.")
			}
			base, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			client, ok := base.(restartReportClient)
			if !ok {
				return cliErrorf("Restart reports are unavailable.")
			}
			ctx := withClientAgentCredentials(cmd.Context(), agentCredentialsFromEnv(deps))
			q := profileQueryValues(ctx, url.Values{listLimitField: {strconv.Itoa(limit)}})
			if len(args) == 0 {
				var history contract.RestartHistory
				if err := client.doJSON(
					ctx,
					http.MethodGet,
					contract.DaemonRestartsPath,
					q,
					nil,
					&history,
				); err != nil {
					return err
				}
				return writeCommandOutput(cmd, restartHistoryOutput(history))
			}
			path, err := restartReportPath(args[0])
			if err != nil {
				return err
			}
			if cursor != "" {
				q.Set(cliCursorKey, cursor)
			}
			var report contract.RestartReport
			if err := client.doJSON(ctx, http.MethodGet, path, q, nil, &report); err != nil {
				return err
			}
			row := func(item contract.RestartReportItem) []string {
				return []string{item.Label, string(item.Outcome), item.Reason}
			}
			return writeCommandOutput(
				cmd,
				listBundle(
					report,
					report.Items,
					"Restart report",
					[]string{"Item", "Result", cliReasonValue},
					cliItemsKey,
					[]string{sessionLabelKey, cliOutcomeKey, cliReasonKey},
					func(item contract.RestartReportItem) []string {
						return []string{
							item.Label,
							restartOutcomeLabel(item.Outcome),
							restartItemReasonLabel(item.Kind, item.Reason),
						}
					},
					row,
				),
			)
		},
	}
	cmd.Flags().IntVar(&limit, listLimitField, 20, "Maximum entries per page (1 to 50)")
	cmd.Flags().StringVar(&cursor, cliCursorKey, "", "Read the next page of a restart report")
	configureRootProfileFlag(cmd)
	configureHistoricalProfileReadCommand(cmd, deps)
	return cmd
}

func restartOutcomeLabel(outcome contract.RestartOutcome) string {
	if outcome == restartNeedsYouKey {
		return humanLabel("Needs you")
	}
	return humanLabel(string(outcome))
}

func restartItemReasonLabel(kind contract.RestartItemKind, reason string) string {
	if kind == terminalCommandKey {
		switch reason {
		case "port_in_use":
			return humanLabel("Another process uses the port.")
		case "previous_process_uncertain":
			return humanLabel("CompozyOS cannot confirm that the previous process stopped.")
		case "approval_required":
			return humanLabel("The command requires approval.")
		case "attempt_limit":
			return humanLabel("The command reached the attempt limit.")
		case "start_failed":
			return humanLabel("The command did not start.")
		case daemonDisabledKey:
			return humanLabel("Automatic restart is off.")
		case "session_unavailable":
			return humanLabel("The session is unavailable.")
		case "expired":
			return humanLabel("The restart period expired.")
		case "scope_changed":
			return humanLabel("The command scope changed.")
		case "sequence_exhausted":
			return humanLabel("The terminal reached its output sequence limit.")
		case "not_command":
			return humanLabel("The terminal has no saved command.")
		case "secret":
			return humanLabel("The command contains a secret.")
		}
	}
	return restartReasonLabel(reason)
}

func restartReasonLabel(reason string) string {
	switch reason {
	case "":
		return ""
	case "directory_missing":
		return humanLabel("The project directory is missing.")
	case "worktree_missing":
		return humanLabel("The worktree is missing.")
	case "provider_unavailable":
		return humanLabel("The provider is unavailable.")
	case "operator_stop":
		return humanLabel("The operator stopped the daemon.")
	case "crash_loop":
		return humanLabel("The daemon stopped repeatedly.")
	case "interruption_too_old":
		return humanLabel("The interruption is at least 24 hours old.")
	case "attempt_limit":
		return humanLabel("The session reached the attempt limit.")
	case daemonDisabledKey:
		return humanLabel("Automatic continuation is off.")
	case "permissions_changed":
		return humanLabel("The permissions changed.")
	case "archived":
		return humanLabel("The session is archived.")
	case "question_expired":
		return humanLabel("The question expired.")
	case "continuation_failed":
		return humanLabel("CompozyOS could not continue the turn. Try again.")
	case "pending_interaction":
		return humanLabel("A question needs an answer.")
	case "canceled_by_restart":
		return humanLabel("The restart canceled the request.")
	case "survived":
		return humanLabel("The process is still running.")
	case "stale_interruption":
		return humanLabel("This work already has a result. Read the session again.")
	default:
		return humanLabel("Unknown")
	}
}

func restartHistoryOutput(history contract.RestartHistory) outputBundle {
	row := func(r contract.RestartSummary) []string {
		when := ""
		if r.ReadyAt != nil {
			when = r.ReadyAt.Format(time.RFC3339)
		}
		return []string{
			r.ID,
			when,
			string(r.Kind),
			r.Cause,
			strconv.FormatInt(r.Counts.Continued, 10),
			strconv.FormatInt(r.Counts.Ended, 10),
			strconv.FormatInt(r.Counts.NeedsYou, 10),
		}
	}
	return listBundle(
		history,
		history.Restarts,
		"Restart history",
		[]string{"ID", "When", cliKindValue, restartCauseValue, "Continued", "Ended", "Needs you"},
		"restarts",
		[]string{"id", "ready_at", cliKindKey, "cause", "continued", "ended", restartNeedsYouKey},
		func(r contract.RestartSummary) []string {
			values := row(r)
			if r.ReadyAt != nil {
				values[1] = r.ReadyAt.Local().Format("2006-01-02 15:04")
			}
			values[2], values[3] = humanLabel(values[2]), humanLabel(values[3])
			return values
		},
		row,
	)
}

func continueRestartTurns(ctx context.Context, cmd *cobra.Command, base DaemonClient, id string) error {
	path, err := restartReportPath(id)
	if err != nil {
		return err
	}
	client, ok := base.(restartReportClient)
	if !ok {
		return cliErrorf("Restart reports are unavailable.")
	}
	var result contract.RestartContinueResponse
	if err := client.doJSON(
		ctx,
		http.MethodPost,
		path+"/continue",
		profileQueryValues(ctx, nil),
		nil,
		&result,
	); err != nil {
		return err
	}
	row := func(r contract.RestartContinueResult) []string {
		return []string{r.SessionID, string(r.Status), r.Reason}
	}
	return writeCommandOutput(
		cmd,
		listBundle(
			result,
			result.Results,
			"Interrupted turns",
			[]string{sessionSessionValue, "Status", cliReasonValue},
			"results",
			[]string{sessionSessionIDKey, sessionStatusKey, cliReasonKey},
			func(r contract.RestartContinueResult) []string {
				return []string{r.SessionID, humanLabel(string(r.Status)), restartReasonLabel(r.Reason)}
			},
			row,
		),
	)
}
