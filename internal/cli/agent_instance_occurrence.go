package cli

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/spf13/cobra"
)

const instanceCallAllowed = "allowed"

type agentInstanceOccurrenceClient interface {
	AgentInstanceOccurrence(context.Context, string, string) (contract.AgentInstanceOccurrenceResponse, error)
}

var _ agentInstanceOccurrenceClient = (*daemonClient)(nil)

func (c *daemonClient) AgentInstanceOccurrence(
	ctx context.Context,
	id, occurrence string,
) (contract.AgentInstanceOccurrenceResponse, error) {
	var result contract.AgentInstanceOccurrenceResponse
	err := c.doJSON(
		ctx,
		"GET",
		"/api/agent-instances/"+url.PathEscape(id)+"/occurrences/"+url.PathEscape(occurrence),
		nil,
		nil,
		&result,
	)
	return result, err
}

func waitInstanceOccurrence(
	cmd *cobra.Command,
	client agentInstanceOccurrenceClient,
	id, occurrence string,
	interval time.Duration,
) error {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		result, err := client.AgentInstanceOccurrence(cmd.Context(), id, occurrence)
		if err != nil {
			return err
		}
		if result.State == "finished" {
			err := writeCommandOutput(cmd, outputBundle{jsonValue: result,
				human: func() (string, error) { return instanceOccurrenceText(cmd.Context(), client, id, result) },
				json:  func(cmd *cobra.Command) error { return writeJSONLineWithoutWorkspaceResolution(cmd, result) },
				jsonl: func(cmd *cobra.Command) error { return writeJSONLineWithoutWorkspaceResolution(cmd, result) },
			})
			if err != nil {
				return err
			}
			if result.Preview &&
				(result.ReadStatus == cliStatusFailed || result.ReadStatus == "incomplete_read" ||
					result.Result == cliStatusFailed) {
				return &commandExitError{code: 1}
			}
			return nil
		}
		select {
		case <-cmd.Context().Done():
			return cmd.Context().Err()
		case <-ticker.C:
		}
	}
}

func newAgentInstanceOccurrenceCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:   "occurrence <occurrence-id>",
		Short: "Read an instance check occurrence",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			bindInstanceCaller(cmd, deps)
			base, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			instances, ok := base.(agentInstancesClient)
			if !ok {
				return cliErrorf(agentInstancesUnavailable)
			}
			reader, ok := base.(agentInstanceOccurrenceClient)
			if !ok {
				return cliErrorf("cli: instance occurrences unavailable")
			}
			query := url.Values{"all_workspaces": {toolBoolTrue}, listLimitField: {"100"}}
			for {
				page, err := instances.ListAgentInstances(cmd.Context(), query)
				if err != nil {
					return err
				}
				for i := range page.Instances {
					instance := &page.Instances[i]
					result, err := reader.AgentInstanceOccurrence(cmd.Context(), instance.ID, args[0])
					if err == nil {
						if observedReadFailure(result) {
							return writeInstanceResult(cmd, result, func() string {
								return observedOccurrenceText(result, instance.NextWakeAt, deps.now())
							})
						}
						return writeInstanceOutput(
							cmd,
							result,
							fmt.Sprintf(
								"%s\t%s\t%s\n",
								humanLabel(result.State),
								humanCheckResult(result.Result),
								humanCheckReason(result.Reason),
							)+readAuditText(
								result.ReadAudit,
								result.ToolCalls,
							),
						)
					}
					apiErr, ok := errors.AsType[*daemonAPIError](err)
					if !ok || apiErr.statusCode != 404 {
						return err
					}
				}
				if page.NextCursor == "" {
					return cliErrorf("cli: occurrence not found")
				}
				query.Set("cursor", page.NextCursor)
			}
		},
	}
}

func instanceOccurrenceText(
	ctx context.Context,
	client agentInstanceOccurrenceClient,
	id string,
	result contract.AgentInstanceOccurrenceResponse,
) (string, error) {
	if result.Preview {
		var text strings.Builder
		fmt.Fprintf(
			&text,
			humanLabel("Preview %s (%s)\n"),
			humanCheckResult(result.Result),
			humanCheckReason(result.Reason),
		)
		text.WriteString(readAuditText(result.ReadAudit, result.ToolCalls))
		for _, proposal := range result.PreviewProposals {
			fmt.Fprintln(&text, proposal.Title)
			fmt.Fprintln(&text, proposal.Body)
		}
		if summary := result.PreviewSummary; summary != nil {
			fmt.Fprintln(&text, summary.Title)
			fmt.Fprintln(&text, summary.Body)
		}
		return text.String(), nil
	}
	var audit string
	if observedReadFailure(result) {
		audit = readAuditText(result.ReadAudit, result.ToolCalls)
	}
	if result.Result != "reported" || result.ReportID == "" {
		return fmt.Sprintf(
			humanLabel("Check finished: %s (%s)\n"),
			humanCheckResult(result.Result),
			humanCheckReason(result.Reason),
		) + audit, nil
	}
	reports, ok := client.(agentInstancesClient)
	if !ok {
		return "", cliErrorf("cli: instance reports unavailable")
	}
	query := url.Values{listLimitField: {"100"}}
	for {
		page, err := reports.AgentInstanceReports(ctx, id, query)
		if err != nil {
			return "", err
		}
		for i := range page.Reports {
			report := &page.Reports[i]
			if report.ID != result.ReportID {
				continue
			}
			noun := "proposals"
			if len(report.Proposals) == 1 {
				noun = "proposal"
			}
			return fmt.Sprintf(
				humanLabel("Check finished: %s %s %s\n"),
				OutputHuman.count(len(report.Proposals)),
				humanLabel(noun),
				humanLabel(report.State),
			) + audit, nil
		}
		if page.NextCursor == "" {
			return "", cliErrorf("cli: completed check report not found")
		}
		query.Set("cursor", page.NextCursor)
	}
}

func humanCheckResult(result string) string {
	return humanState("check_result.", result)
}

func humanCheckReason(reason string) string {
	if usePortuguese() {
		if label, ok := portugueseOutput()["check_reason."+reason]; ok {
			return label
		}
	}
	return reason
}

func observedReadFailure(result contract.AgentInstanceOccurrenceResponse) bool {
	return len(result.UnsatisfiedReads) > 0 && result.UnsatisfiedReads[0].Observed
}

func observedOccurrenceText(result contract.AgentInstanceOccurrenceResponse, next string, now time.Time) string {
	var b strings.Builder
	reason := humanLabel("A read failed and was not repeated.")
	if result.Result == "reported" || result.Result == "proposal" {
		reason = humanLabel("A read failed. The proposals are available.")
	}
	fmt.Fprintf(&b, "%s\t%s\n%s\t%s\n", humanLabel("Result"), humanLabel("incomplete"), humanLabel("Reason"), reason)
	label := humanLabel("Reads")
	for _, c := range result.ToolCalls {
		if c.Access != "read" || c.Decision != instanceCallAllowed {
			continue
		}
		if c.Outcome == "ok" {
			fmt.Fprintf(&b, "%s\t%s\t%s\n", label, humanCheckResult(c.Outcome), c.ToolID)
		} else {
			code := c.ErrorCode
			if code == "tool_timed_out" {
				code = humanLabel("timeout")
			}
			if code == "" {
				code = humanCheckResult(c.Outcome)
			}
			fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%s\n", label, humanLabel("failed"), c.ToolID, code,
				fmt.Sprintf(humanLabel("call %s"), humanNumber(c.Seq)))
		}
		label = ""
	}
	if due, err := time.Parse(time.RFC3339Nano, next); !result.Preview && err == nil && due.After(now) {
		minutes := int64((due.Sub(now) + time.Minute - 1) / time.Minute)
		wait := humanLabel("In 1 minute")
		if minutes > 1 {
			wait = fmt.Sprintf(humanLabel("In %s minutes"), humanNumber(minutes))
		}
		fmt.Fprintf(&b, "%s\t%s\n", humanLabel("Next"), wait)
	}
	return b.String()
}
