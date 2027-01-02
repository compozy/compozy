package cli

import (
	"errors"
	"strings"
	"time"

	model "github.com/compozy/compozy/internal/automation/model"
	"github.com/spf13/cobra"
)

const failureLimitFlag = "failure-limit"

type responsibilityFlags struct {
	PrecheckFile                                                         string
	ClearPrecheck                                                        bool
	Reads                                                                []string
	ClearReads                                                           bool
	ActionID, Timezone, ExpiresAt, DeliveryMode                          string
	ClearTimezone, ClearExpiresAt, IgnoreQuietWindow, RespectQuietWindow bool
	FailureLimit                                                         int
}

func (f *responsibilityFlags) bind(cmd *cobra.Command, update bool) {
	flags := cmd.Flags()
	bindRequiredReads(cmd, &f.Reads)
	flags.StringVar(&f.PrecheckFile, precheckFileFlag, "", "Path to a JSON precheck file")
	flags.StringVar(&f.Timezone, "timezone", "", "IANA time zone for the schedule")
	flags.StringVar(&f.ExpiresAt, "expires-at", "", "Expiration time in RFC3339 format")
	flags.StringVar(&f.ActionID, "action", "", "Action ID for Check mode. Use an empty ID to remove the link.")
	flags.StringVar(&f.DeliveryMode, "delivery-mode", "", "Instance delivery mode (act, check or report_always)")
	flags.BoolVar(&f.IgnoreQuietWindow, "ignore-quiet-window", false, "Run this job outside active days and hours")
	if update {
		flags.BoolVar(&f.ClearPrecheck, "clear-precheck", false, "Remove the precheck")
		cmd.MarkFlagsMutuallyExclusive(precheckFileFlag, "clear-precheck")
		flags.BoolVar(&f.ClearReads, "clear-require-reads", false, "Remove all required reads")
		cmd.MarkFlagsMutuallyExclusive("require-read", "clear-require-reads")
		flags.BoolVar(&f.ClearTimezone, "clear-timezone", false, "Use the daemon time zone")
		flags.BoolVar(&f.ClearExpiresAt, "clear-expires-at", false, "Remove the expiration time")
		flags.BoolVar(
			&f.RespectQuietWindow,
			"respect-quiet-window",
			true,
			"Honor active days, active hours and quiet windows",
		)
		cmd.MarkFlagsMutuallyExclusive("timezone", "clear-timezone")
		cmd.MarkFlagsMutuallyExclusive("expires-at", "clear-expires-at")
		cmd.MarkFlagsMutuallyExclusive("ignore-quiet-window", "respect-quiet-window")
	}
	failureLimit := 0
	if !update {
		failureLimit = model.DefaultFailureLimit()
	}
	flags.IntVar(
		&f.FailureLimit,
		failureLimitFlag,
		failureLimit,
		"Pause the job after this many failed runs in a row (0 keeps the job on)",
	)
}

func (f responsibilityFlags) expiry(cmd *cobra.Command) (*time.Time, error) {
	if !cmd.Flags().Changed("expires-at") {
		return nil, nil
	}
	return model.ParseJobExpiry(f.ExpiresAt)
}

func (f responsibilityFlags) apply(
	cmd *cobra.Command,
	req *AutomationJobUpdateRequest,
	current func() (JobRecord, error),
) error {
	check, err := f.precheck(cmd)
	if err != nil {
		return err
	}
	req.Precheck, req.ClearPrecheck = check, f.ClearPrecheck
	if f.ClearReads {
		req.RequiredReads = new([]model.RequiredReadSpec{})
	}
	if len(f.Reads) > 0 {
		reads, err := parseRequiredReads(f.Reads)
		if err != nil {
			return withCommandExitCode(2, err)
		}
		req.RequiredReads = &reads
	}
	expiry, err := f.expiry(cmd)
	if err != nil {
		return err
	}
	req.ExpiresAt, req.ClearExpiresAt = expiry, f.ClearExpiresAt
	if cmd.Flags().Changed("action") {
		req.ActionID = new(f.ActionID)
	}
	if cmd.Flags().Changed("delivery-mode") {
		req.DeliveryMode = new(f.DeliveryMode)
	}
	if cmd.Flags().Changed("respect-quiet-window") {
		req.RespectQuietWindow = new(f.RespectQuietWindow)
	}
	if cmd.Flags().Changed("ignore-quiet-window") {
		req.RespectQuietWindow = new(!f.IgnoreQuietWindow)
	}
	if cmd.Flags().Changed(failureLimitFlag) {
		req.FailureLimit = new(f.FailureLimit)
	}
	if !cmd.Flags().Changed("timezone") && !f.ClearTimezone {
		return nil
	}
	if req.Schedule == nil {
		job, err := current()
		if err != nil {
			return err
		}
		if job.Schedule == nil {
			return model.ErrInvalidScheduleTimezone
		}
		req.Schedule = new(*job.Schedule)
	}
	req.Schedule.Timezone = f.Timezone
	return req.Schedule.Validate(automationScheduleKey)
}

// Agent previews and scheduled checks share the required-read validator.
func renderAutomationInputError(err error) (string, bool) {
	if !usePortuguese() || (!errors.Is(err, model.ErrInvalidRequiredRead) &&
		!errors.Is(err, model.ErrInvalidExpiresAt) && !errors.Is(err, model.ErrInvalidScheduleTimezone)) {
		return "", false
	}
	const prefix = "cli: "
	detail, prefixed := strings.CutPrefix(err.Error(), prefix)
	message := OutputHuman.domainLabel("automation_input.", detail)
	if message == detail {
		return "", false
	}
	if prefixed {
		message = prefix + message
	}
	return humanLabel(humanErrorPrefix) + message, true
}
