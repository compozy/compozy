package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/compozy/compozy/internal/api/contract"
	"github.com/compozy/compozy/internal/computers/sshsetup"
	"github.com/compozy/compozy/internal/remoteproto"
)

const (
	computerFlagName     = "computer"
	localComputer        = "local"
	automaticComputer    = "auto"
	computerNotFoundCode = "computer_not_found"
)

func configureRootComputerFlag(root *cobra.Command, deps *commandDeps) {
	flags := root.PersistentFlags()
	value := flags.String(computerFlagName, "", "Target a computer by name or ID")
	deps.computerTarget = func() (string, bool) {
		return strings.TrimSpace(*value), flags.Changed(computerFlagName)
	}
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		if err := validateOutputFormat(cmd); err != nil {
			return err
		}
		return validateComputerFlag(cmd)
	}
}

// validateComputerFlag refuses a target that the command would ignore. The name of this computer is always
// correct.
func validateComputerFlag(cmd *cobra.Command) error {
	if !cmd.Flags().Changed(computerFlagName) {
		return nil
	}
	selection, err := cmd.Flags().GetString(computerFlagName)
	if err != nil {
		return err
	}
	selection = strings.TrimSpace(selection)
	verb := commandVerb(cmd)
	scope := commandComputerScope(verb)
	// A group without its own line only prints its help.
	if scope == unknownComputerScope && cmd.HasSubCommands() {
		scope = selectedComputerScope
	}
	switch {
	case selection == "":
		return &computerFlagError{message: "--computer requires a name or ID."}
	case selection == localComputer, scope == selectedComputerScope:
		return nil
	default:
		return computerNotApplicable(cmd, verb)
	}
}

func computerNotApplicable(cmd *cobra.Command, use string) error {
	return &computerFlagError{
		message: fmt.Sprintf(commandLabel(cmd, "--computer doesn't apply to compozy %s."), use),
	}
}

type computerFlagError struct{ message string }

func (e *computerFlagError) Error() string    { return e.message }
func (e *computerFlagError) cliExitCode() int { return 2 }
func (e *computerFlagError) errorPayload() contract.ErrorPayload {
	return contract.ErrorPayload{Code: "flag_not_applicable", Error: e.message}
}

func bridgeClientTarget(ctx context.Context, deps commandDeps, socketPath, selection string) (ClientTarget, error) {
	target := LocalClientTarget(socketPath)
	if selection == localComputer {
		return target, nil
	}
	if selection == "" {
		return ClientTarget{}, &computerFlagError{message: "--computer requires a name or ID."}
	}
	client, err := newClientForTarget(deps, target)
	if err != nil {
		return ClientTarget{}, err
	}
	registry, ok := client.(computerListClient)
	if !ok {
		return ClientTarget{}, cliErrorf("daemon client does not support selecting a computer")
	}
	item, err := resolveComputer(ctx, registry, selection)
	if err != nil {
		return ClientTarget{}, err
	}
	target.computerID = string(item.ID)
	return target, nil
}

func resolveComputer(ctx context.Context, client computerListClient, selection string) (contract.Computer, error) {
	list, err := client.ListComputers(ctx)
	if err != nil {
		return contract.Computer{}, err
	}
	if idx := slices.IndexFunc(list.Computers, func(item contract.Computer) bool {
		return item.ID == remoteproto.ComputerID(selection)
	}); idx >= 0 {
		return list.Computers[idx], nil
	}
	var found *contract.Computer
	for _, item := range list.Computers {
		if item.Name != selection {
			continue
		}
		if found != nil {
			return contract.Computer{}, &daemonAPIError{statusCode: http.StatusConflict, payload: contract.ErrorPayload{
				Code: "computer_ambiguous", Error: "More than one computer has this name. Use its ID.",
			}}
		}
		found = new(item)
	}
	if found != nil {
		return *found, nil
	}
	return contract.Computer{}, &daemonAPIError{statusCode: http.StatusNotFound, payload: contract.ErrorPayload{
		Code: computerNotFoundCode, Error: "Computer not found.",
	}}
}

func renderComputerExecutionError(err error) (string, bool) {
	if !usePortuguese() {
		return "", false
	}
	if flag, ok := errors.AsType[*computerFlagError](err); ok {
		return humanLabel(humanErrorPrefix) + humanLabel(flag.message), true
	}
	if failure, ok := errors.AsType[*daemonAPIError](err); ok {
		switch failure.payload.Code {
		case "computer_ambiguous", computerNotFoundCode, "computer_route_not_found", "computer_offline",
			"computer_response_timeout", "computer_request_failed", "hosted_route_tls_failed", "remote_session_expired",
			"computer_disabled", "plan_required", "route_identity_mismatch", "tls_pin_mismatch", "computer_incompatible",
			"claim_token_not_remote", "route_not_remote", sshsetup.CodeAuthFailed:
			if message, found := portugueseOutput()[failure.payload.Error]; found {
				return humanLabel(humanErrorPrefix) + message, true
			}
		}
	}
	return "", false
}
