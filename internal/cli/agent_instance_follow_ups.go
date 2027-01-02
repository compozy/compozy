package cli

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/followups"
	"github.com/spf13/cobra"
)

const followUpsCommand = "follow-ups"
const followUpReschedule = "reschedule"
const followUpExpects = "expects"
const autoMemoryCommand = "auto-memory"

type followUpClient interface {
	agentInstancesClient
	doJSON(context.Context, string, string, url.Values, any, any) error
}

var _ followUpClient = (*daemonClient)(nil)

func newInstanceAutomationCommand(deps commandDeps, name string) *cobra.Command {
	parent := &cobra.Command{Use: name, Short: "Control automatic memory for an agent instance"}
	if name == followUpsCommand {
		parent.Short = "Manage commitments and expected replies"
		for _, action := range []string{
			cliListVerb, cliAddVerb, proposalSnooze, cliDoneKey, proposalDismiss, followUpReschedule,
		} {
			parent.AddCommand(newFollowUpAction(deps, name, action))
		}
	}
	for _, action := range []string{"on", cliOffValue} {
		parent.AddCommand(newFollowUpAction(deps, name, action))
	}
	return parent
}

type followUpOptions struct {
	requestID string
	agentInstanceOptions
	title, due, until, evidence, kind, owner                       string
	expects, person, subject, sourceTool, sourceAccount, sourceRef string
}

func newFollowUpAction(deps commandDeps, feature, action string) *cobra.Command {
	var opts followUpOptions
	descriptions := map[string]string{
		cliListVerb:        "List follow-ups",
		cliAddVerb:         "Add a follow-up",
		cliDoneKey:         "Complete a follow-up",
		proposalSnooze:     "Snooze a follow-up",
		proposalDismiss:    "Dismiss a follow-up",
		followUpReschedule: "Change the due date or expected answer of a follow-up",
		"on":               "Enable this feature",
		cliOffValue:        "Disable this feature",
	}
	cmd := &cobra.Command{Use: action + " <follow-up-id>", Short: descriptions[action], Args: exactOneNonBlankArg()}
	flags := cmd.Flags()
	switch action {
	case cliListVerb, cliAddVerb, "on", cliOffValue:
		cmd.Use = action + " <agent-or-instance-id>"
		flags.String(workspaceSkillSource, "", "Workspace ID, name, or path")
		flags.BoolVar(&opts.global, "global", false, "Use the global scope")
		cmd.MarkFlagsMutuallyExclusive("global", workspaceSkillSource)
	}
	switch action {
	case cliAddVerb:
		flags.StringVar(&opts.requestID, "request-id", "", "Reuse this ID to retry the same follow-up")
		flags.StringVar(&opts.person, "person", "", "Person who sends or receives the message")
		flags.StringVar(&opts.subject, "subject", "", "Message subject or expected file name")
		flags.StringVar(&opts.sourceTool, "source-tool", "", "Tool that reads the messages")
		flags.StringVar(&opts.sourceAccount, "source-account", "", "Account that contains the messages")
		flags.StringVar(&opts.sourceRef, "source-ref", "", "Message thread ID")
		flags.StringVar(&opts.title, "title", "", "Follow-up title")
		flags.StringVar(&opts.kind, "kind", "commitment", "Follow-up kind (commitment or reply)")
		flags.StringVar(&opts.owner, "owner", "person", "Owner (person, agent or third_party)")
	case cliListVerb:
		flags.StringVar(&opts.state, cliOutputStateKey, "", "Filter by state")
	case proposalSnooze:
		flags.StringVar(&opts.until, "until", "", "Date or time to resume the follow-up")
	case cliDoneKey:
		flags.StringVar(&opts.evidence, cliEvidenceKey, "", "Evidence of completion")
	}
	if action == cliAddVerb || action == followUpReschedule {
		expected := ""
		if action == cliAddVerb {
			expected = "reply"
		}
		flags.StringVar(&opts.expects, followUpExpects, expected, "Expected answer (reply, approval or item)")
		flags.StringVar(&opts.due, "due", "", "Due date or time")
	}
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		base, err := clientFromDeps(deps)
		if err != nil {
			return err
		}
		client, ok := base.(followUpClient)
		if !ok {
			return cliErrorf(agentInstancesUnavailable)
		}
		cmd.SetContext(withClientAgentCredentials(cmd.Context(), agentCredentialsFromEnv(deps)))
		target := strings.TrimSpace(args[0])
		if flags.Lookup(workspaceSkillSource) == nil {
			return opts.change(cmd, client, action, target)
		}
		query, err := opts.query(cmd, deps, base, configShowKey)
		if err != nil {
			return err
		}
		id, err := resolveInstanceID(cmd, client, target, query.Get(workspaceSkillSource))
		if err != nil {
			return err
		}
		return opts.run(cmd, client, feature, action, id)
	}
	return cmd
}

func (o followUpOptions) run(cmd *cobra.Command, client followUpClient, feature, action, id string) error {
	path := "/api/agent-instances/" + url.PathEscape(id)
	switch action {
	case "on", cliOffValue:
		enabled := action == "on"
		input := contract.AgentInstanceUpdateRequest{}
		if feature == autoMemoryCommand {
			input.AutoMemoryEnabled = &enabled
		} else {
			input.FollowUpsEnabled = &enabled
		}
		var result contract.AgentInstanceResponse
		if err := client.doJSON(cmd.Context(), http.MethodPatch, path, nil, input, &result); err != nil {
			return err
		}
		label := humanLabel("Follow-ups")
		if feature == autoMemoryCommand {
			label = humanLabel("Automatic memory")
		}
		return writeInstanceOutput(
			cmd,
			result,
			fmt.Sprintf(
				humanLabel("%s is %s for %s.\n"),
				label,
				humanState("approval.", action),
				result.Instance.AgentName,
			),
		)
	case cliListVerb:
		var result contract.FollowUpsResponse
		query := url.Values{}
		if o.state != "" {
			query.Set(cliOutputStateKey, o.state)
		}
		if err := client.doJSON(cmd.Context(), http.MethodGet, path+"/follow-ups", query, nil, &result); err != nil {
			return err
		}
		return writeInstanceResult(cmd, result, func() string { return followUpText(result.FollowUps) })
	default:
		if strings.TrimSpace(o.title) == "" {
			return cliErrorf("Specify a follow-up title.")
		}
		input := contract.AddFollowUpRequest{Title: o.title, Kind: o.kind, Owner: o.owner,
			Expects: o.expects, Person: o.person, Subject: o.subject, SourceTool: o.sourceTool,
			SourceAccount: o.sourceAccount, SourceRef: o.sourceRef}
		if cmd.Flags().Changed("request-id") {
			requestID, err := changedNonEmptyStringFlag(cmd, "request-id", o.requestID)
			if err != nil {
				return err
			}
			if err := requireFollowUpRequestID(cmd.Context(), client); err != nil {
				return err
			}
			input.RequestID = requestID
		}
		if o.due != "" {
			due, dateOnly, zone, err := followUpTime(o.due)
			if err != nil {
				return err
			}
			input.DueAt, input.DueDateOnly, input.Timezone = due, dateOnly, zone
		}
		return writeFollowUp(cmd, client, http.MethodPost, path+"/follow-ups", input, "")
	}
}

func requireFollowUpRequestID(ctx context.Context, client followUpClient) error {
	var identity contract.RuntimeIdentityPayload
	if err := client.doJSON(ctx, http.MethodGet, "/api/status/identity", nil, nil, &identity); err != nil {
		return wrapCLIError("Cannot confirm support for --request-id. The CLI did not send the follow-up.", err)
	}
	if !slices.Contains(identity.Capabilities, contract.CapabilityFollowUpRequestID) {
		return cliErrorf("Update the daemon to use --request-id. The CLI did not send the follow-up.")
	}
	return nil
}

func (o followUpOptions) change(cmd *cobra.Command, client followUpClient, action, id string) error {
	if id == "." || id == ".." || strings.ContainsAny(id, "/\\") {
		return cliErrorf("Specify a follow-up ID.")
	}
	var input contract.UpdateFollowUpRequest
	switch action {
	case proposalSnooze:
		until, _, _, err := followUpTime(o.until)
		if err != nil {
			return err
		}
		input.State, input.SnoozedUntil = "snoozed", until
	case cliDoneKey:
		input.State, input.Evidence = cliDoneKey, o.evidence
	case proposalDismiss:
		input.State = "dismissed"
	case followUpReschedule:
		if cmd.Flags().Changed(followUpExpects) {
			expects, err := changedNonEmptyStringFlag(cmd, followUpExpects, o.expects)
			if err != nil {
				return err
			}
			input.Expects = expects
		}
		if input.Expects == "" || cmd.Flags().Changed("due") {
			due, dateOnly, zone, err := followUpTime(o.due)
			if err != nil {
				return err
			}
			input.DueAt, input.DueDateOnly, input.Timezone = due, dateOnly, zone
		}
	}
	return writeFollowUp(
		cmd,
		client,
		http.MethodPatch,
		"/api/agent-instances/@owner/follow-ups/"+url.PathEscape(id),
		input,
		input.Expects,
	)
}

func writeFollowUp(cmd *cobra.Command, client followUpClient, method, path string, input any, expects string) error {
	var result contract.FollowUpResponse
	if err := client.doJSON(cmd.Context(), method, path, nil, input, &result); err != nil {
		return err
	}
	if expects != "" && result.FollowUp.Expects != expects {
		if due := followUpDeadline(&result.FollowUp, localizedCommand(cmd)); due != "" {
			return cliErrorf(
				"The daemon did not confirm the expected answer %q. The saved deadline is %s.",
				expects,
				due,
			)
		}
		return cliErrorf("The daemon did not confirm the expected answer %q.", expects)
	}
	return writeInstanceResult(cmd, result, func() string { return followUpText([]followups.Item{result.FollowUp}) })
}

func followUpTime(raw string) (*time.Time, bool, string, error) {
	for _, layout := range []string{time.DateOnly, "2006-01-02T15:04", time.RFC3339} {
		at, err := time.ParseInLocation(layout, raw, time.Local)
		if err == nil {
			return &at, layout == time.DateOnly, time.Local.String(), nil
		}
	}
	return nil, false, "", cliErrorf("Specify a date, a local time or an RFC 3339 timestamp.")
}

func followUpDeadline(item *followups.Item, localized bool) string {
	if item.DueAt == nil {
		return ""
	}
	if !item.DueDateOnly {
		if localized {
			return humanTimePtr(item.DueAt)
		}
		return item.DueAt.UTC().Format(time.RFC3339)
	}
	zone, err := time.LoadLocation(item.Timezone)
	if err != nil {
		zone = time.Local
	}
	day := item.DueAt.In(zone).Format(time.DateOnly)
	if localized {
		return humanDateOnly(day)
	}
	return day
}

func followUpText(items []followups.Item) string {
	if len(items) == 0 {
		return humanLabel("No follow-ups.\n")
	}
	var out strings.Builder
	out.WriteString(humanLabel("ID\tDue\tType\tTitle\tState\n"))
	for _, item := range items {
		due := followUpDeadline(&item, true)
		state := humanState("follow_up.", item.State)
		if item.SnoozedUntil != nil {
			state += " " + humanTimePtr(item.SnoozedUntil)
		}
		if item.LastCheckError == followups.AnswerUnreadable {
			state += humanLabel(", cannot read the answer")
		} else if item.AnswerMessageID != "" {
			state += fmt.Sprintf(humanLabel(", %s wrote %q (%s)"), item.Person, item.AnswerText,
				humanState("follow_up.", item.AnswerVerdict))
		}
		if item.LastCheckError != "" && item.LastCheckError != followups.AnswerUnreadable {
			state += fmt.Sprintf(humanLabel(", last check failed: %s"), item.LastCheckError)
		}
		kind := item.Kind
		if item.Expects == followups.Approval {
			kind = item.Expects
		}
		if item.Expects == followups.ExpectedItem {
			kind = cliFileKey
		}
		fmt.Fprintf(&out, "%s\t%s\t%s\t%s\t%s\n", item.ID, due, humanState("follow_up.", kind), item.Title, state)
	}
	return out.String()
}
