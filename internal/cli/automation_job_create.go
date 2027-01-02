package cli

import (
	"strings"

	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/spf13/cobra"
)

type automationJobCreateInput struct {
	responsibilityFlags
	automationCreateTargetInput
	Name                string
	ScopeRaw            string
	WorkspaceRef        string
	ScheduleRaw         string
	CatchUpPolicyRaw    string
	MisfireGraceSeconds int
	RetryRaw            string
	Enabled             bool
}

func runAutomationJobsCreate(
	cmd *cobra.Command,
	deps commandDeps,
	input automationJobCreateInput,
) error {
	client, err := clientFromDeps(deps)
	if err != nil {
		return err
	}
	bindAutomationAuthor(cmd, deps)
	scope, workspaceID, err := resolveAutomationScopeWorkspace(
		cmd,
		deps,
		client,
		input.ScopeRaw,
		input.WorkspaceRef,
	)
	if err != nil {
		return err
	}
	schedule, err := input.schedule(cmd)
	if err != nil {
		return err
	}
	retry, err := parseAutomationRetryFlag(input.RetryRaw)
	if err != nil {
		return err
	}
	target, err := buildAutomationCreateTarget(
		cmd,
		deps,
		client,
		scope,
		workspaceID,
		input.automationCreateTargetInput,
		false,
	)
	if err != nil {
		return err
	}

	expiry, err := input.expiry(cmd)
	if err != nil {
		return err
	}
	reads, err := parseRequiredReads(input.Reads)
	if err != nil {
		return withCommandExitCode(2, err)
	}
	check, err := input.precheck(cmd)
	if err != nil {
		return err
	}
	request := AutomationJobCreateRequest{
		ActionID:            input.ActionID,
		Precheck:            check,
		RequiredReads:       reads,
		TargetInstanceScope: target.InstanceScope, DeliveryMode: input.DeliveryMode, ExpiresAt: expiry,
		Scope:       scope,
		Name:        strings.TrimSpace(input.Name),
		TargetKind:  target.Kind,
		AgentName:   target.AgentName,
		WorkspaceID: workspaceID,
		Prompt:      target.Prompt,
		Schedule:    schedule,
		LoopTarget:  target.LoopTarget,
	}
	input.applyOptionalFlags(cmd, &request)
	if retry != nil {
		request.Retry = retry
	}

	created, err := client.CreateAutomationJob(cmd.Context(), request)
	if err != nil {
		return err
	}
	if request.TargetKind == automationpkg.TargetKindAgentInstance && request.DeliveryMode == "" {
		cmd.PrintErrln(commandLabel(cmd, automationpkg.DeliveryModeWarning))
	}
	return writeCommandOutput(cmd, automationJobBundle(created))
}

func (input *automationJobCreateInput) applyOptionalFlags(cmd *cobra.Command, request *AutomationJobCreateRequest) {
	if cmd.Flags().Changed("ignore-quiet-window") {
		request.RespectQuietWindow = new(!input.IgnoreQuietWindow)
	}
	if cmd.Flags().Changed(failureLimitFlag) {
		request.FailureLimit = new(input.FailureLimit)
	}
	if cmd.Flags().Changed(automationEnabledKey) {
		request.Enabled = new(input.Enabled)
	}
}

func (input *automationJobCreateInput) schedule(cmd *cobra.Command) (automationpkg.ScheduleSpec, error) {
	schedule, err := parseAutomationScheduleFlag(input.ScheduleRaw)
	if err != nil {
		return schedule, err
	}
	schedule.Timezone = input.Timezone
	if err := applyAutomationScheduleReliability(
		cmd,
		&schedule,
		automationScheduleReliabilityInput{
			CatchUpPolicyRaw:    input.CatchUpPolicyRaw,
			MisfireGraceSeconds: input.MisfireGraceSeconds,
		},
	); err != nil {
		return schedule, err
	}
	return schedule, nil
}
