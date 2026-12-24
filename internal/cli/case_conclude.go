package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/compozy/compozy/internal/cases"
	"github.com/spf13/cobra"
)

const cliOutcomePath = "/outcome"

type caseOutcomeClient interface {
	StateCaseOutcome(context.Context, string, cases.OutcomeRequest) (cases.StatedResult, error)
	WithdrawCaseOutcome(context.Context, string) (cases.WithdrawnResult, error)
}

func (c *daemonClient) StateCaseOutcome(
	ctx context.Context,
	id string,
	request cases.OutcomeRequest,
) (cases.StatedResult, error) {
	var result cases.StatedResult
	err := c.doJSON(ctx, http.MethodPost, cliCasesPath+url.PathEscape(id)+cliOutcomePath, nil, request, &result)
	return result, err
}

func (c *daemonClient) WithdrawCaseOutcome(ctx context.Context, id string) (cases.WithdrawnResult, error) {
	var result cases.WithdrawnResult
	err := c.doJSON(ctx, http.MethodDelete, cliCasesPath+url.PathEscape(id)+cliOutcomePath, nil, nil, &result)
	return result, err
}

func caseOutcomeClientFromDeps(deps commandDeps) (caseOutcomeClient, error) {
	client, err := clientFromDeps(deps)
	if err != nil {
		return nil, err
	}
	writer, ok := client.(caseOutcomeClient)
	if !ok {
		return nil, cliErrorf("cli: case statements are unavailable")
	}
	return writer, nil
}

func newCaseConcludeCommand(deps commandDeps) *cobra.Command {
	var as, note string
	var withdraw bool
	cmd := &cobra.Command{
		Use:   "conclude <id>",
		Short: "State how a case ended, or withdraw your statement",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if withdraw == (as != "") {
				return cliErrorf("cli: use either --as or --withdraw")
			}
			client, err := caseOutcomeClientFromDeps(deps)
			if err != nil {
				return err
			}
			if withdraw {
				return runCaseWithdraw(cmd, client, args[0])
			}
			result, err := client.StateCaseOutcome(cmd.Context(), args[0], cases.OutcomeRequest{Kind: as, Note: note})
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, outputBundle{
				jsonValue: result,
				toon:      func() (string, error) { return renderJSONPreview(result) },
				human: func() (string, error) {
					var out strings.Builder
					fmt.Fprintf(
						&out, "%s: %s. %s.\n", OutputHuman.label("Recorded"),
						caseResultLabel(result.Outcome), OutputHuman.label("Stated by you"),
					)
					if result.Case.WorkingSessions > 0 {
						fmt.Fprintf(
							&out, "%s: %d. %s.\n", OutputHuman.label("Sessions still working"),
							result.Case.WorkingSessions, OutputHuman.label("This does not stop them"),
						)
					}
					return out.String(), nil
				},
			})
		},
	}
	cmd.Flags().StringVar(&as, "as", "", "Result to state: resolved or no_action")
	cmd.Flags().StringVar(&note, "note", "", "Reason, up to 500 characters")
	cmd.Flags().BoolVar(&withdraw, "withdraw", false, "Take your statement back")
	configureProfileMutationCommand(cmd, deps)
	return cmd
}

func runCaseWithdraw(cmd *cobra.Command, client caseOutcomeClient, id string) error {
	result, err := client.WithdrawCaseOutcome(cmd.Context(), id)
	if err != nil {
		return err
	}
	return writeCommandOutput(cmd, outputBundle{
		jsonValue: result,
		toon:      func() (string, error) { return renderJSONPreview(result) },
		human: func() (string, error) {
			if !result.Withdrawn {
				return OutputHuman.label("You have no statement on this case") + ".\n", nil
			}
			return fmt.Sprintf(
				"%s: %s. %s: %s.\n",
				OutputHuman.label("Withdrawn"),
				caseResultLabel(result.Outcome),
				OutputHuman.label(
					"The case reads",
				),
				caseStateLabel(&cases.Summary{State: result.Case.State, Worked: true}),
			), nil
		},
	})
}

// caseResultLabel names a result. A stated one has no label of its own.
func caseResultLabel(outcome *cases.Outcome) string {
	switch {
	case outcome == nil:
		return OutputHuman.label(cliUnknownLabel)
	case outcome.Label != "":
		return outcome.Label
	case outcome.Kind == cases.StatementResolved:
		return OutputHuman.label("Resolved")
	case outcome.Kind == cases.StatementNoAction:
		return OutputHuman.label("No action needed")
	case outcome.Kind == cases.StatementSpecRecommended:
		return OutputHuman.label("Handed to Spec Cycle")
	default:
		return outcome.Kind
	}
}

func writeCaseResult(out io.Writer, outcome *cases.Outcome) {
	fmt.Fprintf(out, "%s: %s %s", OutputHuman.label("Result"), caseResultLabel(outcome), outcome.URL)
	if outcome.StatedBy != "" {
		fmt.Fprintf(out, " (%s: %s)", OutputHuman.label("Stated by"), outcome.StatedBy)
	}
	fmt.Fprintln(out)
}
