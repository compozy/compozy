package cli

import (
	"context"
	"fmt"

	"strings"
	"time"

	automationpkg "github.com/compozy/compozy/internal/automation"
	"github.com/spf13/cobra"
)

// Keep the same author on preparatory reads and the final schedule write.
func bindAutomationAuthor(cmd *cobra.Command, deps commandDeps) {
	cmd.SetContext(withClientAgentCredentials(withClientAgentShell(cmd.Context(), deps), agentCredentialsFromEnv(deps)))
}

type automationJobReader interface {
	GetAutomationJob(context.Context, string) (JobRecord, error)
}

const (
	hooksValueKey = "value"
)

const (
	automationAgentValue     = "Agent"
	automationAttemptValue   = "Attempt"
	automationBodyValue      = "Body"
	automationCreatedValue   = "Created"
	automationEnabledValue   = "Enabled"
	automationEndedValue     = "Ended"
	automationErrorValue     = "Error"
	automationEventValue     = "Event"
	automationPathValue      = "Path"
	automationScopeValue     = "Scope"
	automationSessionValue   = "Session"
	automationSourceHeader   = cliSourceHeader
	automationSourceValue    = "Source"
	automationStartedValue   = "Started"
	automationStatusValue    = "Status"
	automationTargetValue    = "Target"
	automationUpdatedValue   = "Updated"
	automationWorkspaceValue = "Workspace"
	automationAgentNameKey   = "agent_name"
	automationAttemptKey     = "attempt"
	automationCreateKey      = "create"
	automationDeleteIDValue  = "delete <id>"
	automationEndedAtKey     = "ended_at"
	automationErrorKey       = "error"
	automationEventKey       = "event"
	automationGetIDValue     = "get <id>"
	automationHistoryIDValue = "history <id>"
	automationJobsKey        = "jobs"
	automationPathKey        = cliPathKey
	automationRootKey        = "automation"
	automationPromptKey      = "prompt"
	automationRetryKey       = "retry"
	automationScheduleKey    = "schedule"
	automationScheduleValue  = "Schedule"
	automationScopeKey       = "scope"
	automationSourceKey      = cliSourceKey
	automationStartedAtKey   = "started_at"
	automationStatusKey      = "status"
	automationTargetKey      = "target"
	automationUpdateIDValue  = "update <id>"
	automationUpdatedAtKey   = "updated_at"
	automationWorkspaceIDKey = "workspace_id"
)

type automationTriggerCommandInput struct {
	automationTemplateFlags
	automationCreateTargetInput
	Name               string
	ScopeRaw           string
	EventRaw           string
	WorkspaceRef       string
	RetryRaw           string
	FilterFlags        []string
	Enabled            bool
	WebhookID          string
	EndpointSlug       string
	WebhookSecretValue string
}

type automationJobUpdateInput struct {
	responsibilityFlags
	JobID               string
	Name                string
	Prompt              string
	ScheduleRaw         string
	CatchUpPolicyRaw    string
	MisfireGraceSeconds int
	RetryRaw            string
	Enabled             bool
	LoopInputCommand    string
}

func newAutomationJobsCreateCommand(deps commandDeps) *cobra.Command {
	input := automationJobCreateInput{}

	cmd := &cobra.Command{
		Use:   automationCreateKey,
		Short: "Create an automation job",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runAutomationJobsCreate(cmd, deps, input)
		},
	}
	input.bind(cmd, false)
	cmd.Flags().StringVar(&input.TargetKind, "target-kind", "", "Target kind (agent, agent_instance or loop)")
	cmd.Flags().StringVar(&input.Name, automationNameKey, "", "Job name")
	cmd.Flags().
		StringVar(&input.ScopeRaw, automationScopeKey, "", "Job scope: user (aliases: @user, global) or workspace")
	cmd.Flags().
		StringVar(
			&input.ScheduleRaw,
			automationScheduleKey,
			"",
			"Schedule spec: <cron-expr>, every:<duration>, or at:<timestamp>",
		)
	bindAutomationScheduleReliabilityFlags(cmd, &input.CatchUpPolicyRaw, &input.MisfireGraceSeconds)
	cmd.Flags().
		StringVar(&input.WorkspaceRef, "workspace", "", "Override workspace binding (ID, name, or path)")
	bindAutomationCreateTargetFlags(cmd, &input.automationCreateTargetInput, false)
	cmd.Flags().
		StringVar(&input.RetryRaw, automationRetryKey, "", `Retry policy: "none", "backoff", or "backoff:<max_retries>:<base_delay>"`)
	cmd.Flags().BoolVar(&input.Enabled, automationEnabledKey, false, "Create the job enabled or disabled")
	mustMarkFlagRequired(cmd, automationNameKey)
	mustMarkFlagRequired(cmd, automationScopeKey)
	mustMarkFlagRequired(cmd, automationScheduleKey)
	configureProfileMutationCommand(cmd, deps)
	return cmd
}

func newAutomationJobsGetCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   automationGetIDValue,
		Short: "Show one automation job",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}

			job, err := client.GetAutomationJob(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationJobBundle(job))
		},
	}
	configureProfileReadCommand(cmd, deps)
	return cmd
}

func newAutomationJobsUpdateCommand(deps commandDeps) *cobra.Command {
	var responsibility responsibilityFlags
	var (
		name                string
		prompt              string
		scheduleRaw         string
		catchUpPolicyRaw    string
		misfireGraceSeconds int
		retryRaw            string
		enabled             bool
		loopInputCommand    string
	)

	cmd := &cobra.Command{
		Use:   automationUpdateIDValue,
		Short: "Update an automation job",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}

			bindAutomationAuthor(cmd, deps)
			request, err := buildAutomationJobUpdateRequest(cmd, client, automationJobUpdateInput{
				responsibilityFlags: responsibility,
				JobID:               args[0],
				Name:                name,
				Prompt:              prompt,
				ScheduleRaw:         scheduleRaw,
				CatchUpPolicyRaw:    catchUpPolicyRaw,
				MisfireGraceSeconds: misfireGraceSeconds,
				RetryRaw:            retryRaw,
				Enabled:             enabled,
				LoopInputCommand:    loopInputCommand,
			})
			if err != nil {
				return err
			}
			if !request.HasChanges() {
				return cliErrorf("cli: automation job update requires at least one change flag")
			}

			updated, err := client.UpdateAutomationJob(cmd.Context(), args[0], request)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationJobBundle(updated))
		},
	}
	responsibility.bind(cmd, true)
	cmd.Flags().StringVar(&name, automationNameKey, "", "Update the job name")
	cmd.Flags().StringVar(&prompt, automationPromptKey, "", "Update the prompt body")
	cmd.Flags().StringVar(
		&scheduleRaw,
		automationScheduleKey,
		"",
		"Update the schedule spec; recurring reliability is preserved unless its flags are set",
	)
	bindAutomationScheduleReliabilityFlags(cmd, &catchUpPolicyRaw, &misfireGraceSeconds)
	cmd.Flags().
		StringVar(&retryRaw, automationRetryKey, "", `Update retry policy: "none", "backoff", or "backoff:<max_retries>:<base_delay>"`)
	cmd.Flags().BoolVar(&enabled, automationEnabledKey, false, "Update the enabled state")
	cmd.Flags().StringVar(
		&loopInputCommand,
		automationLoopInputCommandFlag,
		"",
		"Resolve Loop inputs at each fire by running a shell command in the workspace; empty clears it",
	)
	configureProfileMutationCommand(cmd, deps)
	return cmd
}

func buildAutomationJobUpdateRequest(
	cmd *cobra.Command,
	client automationJobReader,
	input automationJobUpdateInput,
) (AutomationJobUpdateRequest, error) {
	request := AutomationJobUpdateRequest{}
	scheduleChanged := cmd.Flags().Changed(automationScheduleKey)
	reliabilityChanged := automationScheduleReliabilityChanged(cmd)
	if cmd.Flags().Changed(automationNameKey) {
		request.Name = new(strings.TrimSpace(input.Name))
	}
	if cmd.Flags().Changed(automationPromptKey) {
		request.Prompt = new(strings.TrimSpace(input.Prompt))
	}
	if scheduleChanged {
		schedule, err := parseAutomationScheduleFlag(input.ScheduleRaw)
		if err != nil {
			return AutomationJobUpdateRequest{}, err
		}
		request.Schedule = &schedule
	}

	currentLoaded := false
	var current JobRecord
	loadCurrent := func() (JobRecord, error) {
		if currentLoaded {
			return current, nil
		}
		loaded, err := client.GetAutomationJob(cmd.Context(), input.JobID)
		if err != nil {
			return JobRecord{}, err
		}
		current, currentLoaded = loaded, true
		return current, nil
	}
	if err := applyAutomationScheduleUpdate(
		cmd,
		&request,
		input,
		scheduleChanged,
		reliabilityChanged,
		loadCurrent,
	); err != nil {
		return AutomationJobUpdateRequest{}, err
	}
	if err := input.apply(cmd, &request, loadCurrent); err != nil {
		return AutomationJobUpdateRequest{}, err
	}
	if cmd.Flags().Changed(automationRetryKey) {
		retry, err := parseAutomationRetryFlag(input.RetryRaw)
		if err != nil {
			return AutomationJobUpdateRequest{}, err
		}
		if retry == nil {
			return AutomationJobUpdateRequest{}, cliErrorf(automationRetryRequired)
		}
		request.Retry = retry
	}
	if cmd.Flags().Changed(automationEnabledKey) {
		request.Enabled = new(input.Enabled)
	}
	if cmd.Flags().Changed(automationLoopInputCommandFlag) {
		if err := applyAutomationLoopInputCommandUpdate(
			&request,
			input.LoopInputCommand,
			loadCurrent,
		); err != nil {
			return AutomationJobUpdateRequest{}, err
		}
	}
	return request, nil
}

func applyAutomationScheduleUpdate(
	cmd *cobra.Command,
	request *AutomationJobUpdateRequest,
	input automationJobUpdateInput,
	scheduleChanged bool,
	reliabilityChanged bool,
	loadCurrent func() (JobRecord, error),
) error {
	var currentSchedule *automationpkg.ScheduleSpec
	if reliabilityChanged ||
		(scheduleChanged && request.Schedule.Mode != automationpkg.ScheduleModeAt) {
		loaded, err := loadCurrent()
		if err != nil {
			return err
		}
		currentSchedule = loaded.Schedule
	}
	if scheduleChanged &&
		request.Schedule.Mode != automationpkg.ScheduleModeAt &&
		currentSchedule != nil {
		request.Schedule.Timezone = currentSchedule.Timezone
		request.Schedule.CatchUpPolicy = currentSchedule.CatchUpPolicy
		request.Schedule.MisfireGraceSeconds = currentSchedule.MisfireGraceSeconds
	}
	if !reliabilityChanged {
		return nil
	}
	if request.Schedule == nil {
		if currentSchedule == nil {
			return cliErrorf("cli: automation job has no schedule to update reliability")
		}
		request.Schedule = new(*currentSchedule)
	}
	return applyAutomationScheduleReliability(
		cmd,
		request.Schedule,
		automationScheduleReliabilityInput{
			CatchUpPolicyRaw:    input.CatchUpPolicyRaw,
			MisfireGraceSeconds: input.MisfireGraceSeconds,
		},
	)
}

func applyAutomationLoopInputCommandUpdate(
	request *AutomationJobUpdateRequest,
	raw string,
	loadCurrent func() (JobRecord, error),
) error {
	command, err := parseAutomationLoopInputCommand(raw)
	if err != nil {
		return err
	}
	loaded, err := loadCurrent()
	if err != nil {
		return err
	}
	if loaded.LoopTarget == nil {
		return cliErrorf("cli: --loop-input-command requires a Loop target job")
	}
	// Patch only the command field. Rebuilding the whole target from this GET would revert a
	// concurrent edit made between the read and the update.
	request.LoopInputCommand = &command
	return nil
}

func newAutomationJobsDeleteCommand(deps commandDeps) *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   automationDeleteIDValue,
		Short: "Delete an automation job",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}

			current, err := client.GetAutomationJob(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			question := fmt.Sprintf(humanLabel("Delete the automation job %s (%s) for good?"), current.Name, current.ID)
			if err := confirmDestructive(cmd, deps, question, yes); err != nil {
				return err
			}
			if err := client.DeleteAutomationJob(cmd.Context(), args[0]); err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationJobBundle(current))
		},
	}
	bindConfirmFlag(cmd, &yes)
	configureProfileMutationCommand(cmd, deps)
	return cmd
}

func newAutomationJobsTriggerCommand(deps commandDeps) *cobra.Command {
	var wait bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "trigger <id>",
		Short: "Force an immediate automation job run",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("timeout") && !wait {
				return cliErrorf("--timeout requires --wait")
			}
			var waitTimeout []time.Duration
			if wait {
				if _, err := automationpkg.ParseJobWaitTimeout(true, timeout.String()); err != nil {
					return err
				}
				waitTimeout = append(waitTimeout, timeout)
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}

			run, err := client.TriggerAutomationJob(cmd.Context(), args[0], waitTimeout...)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationRunBundle(run))
		},
	}
	cmd.Flags().BoolVar(&wait, "wait", false, "Wait for the run to finish")
	cmd.Flags().DurationVar(
		&timeout, "timeout", automationpkg.DefaultJobWaitTimeout,
		"Completion wait budget with --wait (up to 24h; expiry returns the running receipt)",
	)
	configureProfileMutationCommand(cmd, deps)
	return cmd
}

func newAutomationJobsHistoryCommand(deps commandDeps) *cobra.Command {
	var (
		statusRaw string
		sinceRaw  string
		untilRaw  string
		last      int
		cursor    string
	)

	cmd := &cobra.Command{
		Use:   automationHistoryIDValue,
		Short: "Show run history for one automation job",
		Args:  exactOneNonBlankArg(),
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}

			query, err := parseAutomationRunListQuery(statusRaw, sinceRaw, untilRaw, last, cursor, deps.now)
			if err != nil {
				return err
			}

			runs, err := client.AutomationJobRuns(cmd.Context(), args[0], query)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, automationRunListBundle(runs))
		},
	}
	cmd.Flags().StringVar(&statusRaw, automationStatusKey, "", "Filter by run status")
	cmd.Flags().
		StringVar(&sinceRaw, "since", "", automationRunSinceHelp)
	cmd.Flags().
		StringVar(&untilRaw, "until", "", automationRunUntilHelp)
	cmd.Flags().IntVar(&last, "last", 50, "Maximum runs per page (0 uses 50; maximum 200)")
	cmd.Flags().StringVar(&cursor, "cursor", "", "Continue after page.next_cursor (time filters must be RFC3339)")
	configureProfileReadCommand(cmd, deps)
	addWideTableFlag(cmd)
	return cmd
}
