package cli

import (
	"fmt"
	"strings"

	"github.com/compozy/compozy/internal/agentinstance"
	"github.com/compozy/compozy/internal/automation/model"
	"github.com/spf13/cobra"
)

func bindRequiredReads(cmd *cobra.Command, values *[]string) {
	cmd.Flags().StringArrayVar(values, "require-read", nil,
		"Require id=<id>,tool=<selector>[,arg:<key>=<value>][,complete=true|false]. Repeat for each read.")
}

func parseRequiredReads(values []string) ([]model.RequiredReadSpec, error) {
	var reads []model.RequiredReadSpec
	for _, value := range values {
		var rule model.RequiredReadSpec
		seen := map[string]bool{}
		for pair := range strings.SplitSeq(value, ",") {
			key, v, ok := strings.Cut(pair, "=")
			if !ok || seen[key] {
				return nil, model.ErrInvalidRequiredRead
			}
			seen[key] = true
			switch key {
			case "id":
				rule.ID = v
			case "tool":
				rule.Tool = v
			case "complete":
				if v != toolBoolTrue && v != toolBoolFalse {
					return nil, model.ErrInvalidRequiredRead
				}
				rule.RequireComplete = new(v == toolBoolTrue)
			default:
				name, ok := strings.CutPrefix(key, "arg:")
				if !ok {
					return nil, model.ErrInvalidRequiredRead
				}
				if rule.ExpectedArgs == nil {
					rule.ExpectedArgs = map[string]string{}
				}
				rule.ExpectedArgs[name] = v
			}
		}
		reads = append(reads, rule)
	}
	return reads, model.ValidateRequiredReads(reads)
}

func (options *agentInstanceOptions) bindPreview(cmd *cobra.Command) {
	cmd.Flags().
		BoolVar(&options.readPreview, "read-preview", false, "Run a read-only preview without publishing a report")
	cmd.Flags().StringVar(&options.instruction, "instruction", "", "Give the preview an instruction")
	bindRequiredReads(cmd, &options.reads)
}

func (options *agentInstanceOptions) validatePreview(cmd *cobra.Command) error {
	if options.readPreview && options.dryRun {
		return withCommandExitCode(2, cliErrorf("conflicting_check_mode"))
	}
	if !options.readPreview && (cmd.Flags().Changed("instruction") || cmd.Flags().Changed("require-read")) {
		return withCommandExitCode(2, cliErrorf("preview_fields_require_read_preview"))
	}
	options.request.DryRun = options.dryRun
	if options.readPreview {
		options.request.Mode = "read_preview"
		if cmd.Flags().Changed("instruction") {
			options.request.Instruction = &options.instruction
		}
		rules, err := parseRequiredReads(options.reads)
		if err != nil {
			return withCommandExitCode(2, err)
		}
		options.request.RequiredReads = rules
	}
	return nil
}

func readAuditText(a agentinstance.ReadAudit, calls []agentinstance.CheckInToolCall) string {
	var b strings.Builder
	if a.ReadStatus != "" {
		fmt.Fprintf(&b, humanLabel("  Read status %s\n"), humanCheckResult(a.ReadStatus))
	}
	for _, r := range a.UnsatisfiedReads {
		if r.Observed {
			fmt.Fprintf(
				&b,
				humanLabel("  %s %s (call %s)\n"),
				r.ReadID,
				humanCheckReason(r.Reason),
				humanNumber(r.CallSeq),
			)
			continue
		}
		fmt.Fprintf(&b, "  %s %s\n", r.ReadID, humanCheckReason(r.Reason))
	}
	for _, e := range a.ReadEvidence {
		fmt.Fprintf(
			&b,
			humanLabel("  %s %s #%d %s %s complete=%s %s\n"),
			e.ReadID,
			e.ToolID,
			e.CallSeq,
			e.ResourceRef,
			e.BaselineRef,
			humanBool(e.Complete),
			e.Summary,
		)
	}
	for _, c := range calls {
		fmt.Fprintf(
			&b,
			humanLabel("  %d %s %s %s %s %s %s matched=%s\n"),
			c.Seq,
			c.ToolID,
			humanLabel(c.Access),
			humanCheckResult(c.Outcome),
			humanLabel(c.Decision),
			c.DenyReason,
			c.ErrorCode,
			strings.Join(c.MatchedReadIDs, ","),
		)
	}
	return b.String()
}
