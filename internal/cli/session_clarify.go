package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

const (
	sessionClarifyCommandUse  = "clarify"
	sessionClarifyChoiceFlag  = "choice"
	sessionClarifyChoicesFlag = "choices"
	sessionClarifyTextFlag    = "text"
)

func newSessionClarifyCommand(deps commandDeps) *cobra.Command {
	cmd := &cobra.Command{
		Use:   sessionClarifyCommandUse,
		Short: "Manage live session questions",
	}
	cmd.AddCommand(newSessionClarifyPendingCommand(deps))
	cmd.AddCommand(newSessionClarifyAnswerCommand(deps))
	return cmd
}

func newSessionClarifyPendingCommand(deps commandDeps) *cobra.Command {
	return &cobra.Command{
		Use:     "pending <session-id>",
		Short:   "List live questions awaiting an operator answer",
		Args:    exactOneNonBlankArg(),
		Example: "  compozy session clarify pending sess_123 -o json",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			response, err := client.ListSessionClarifications(cmd.Context(), strings.TrimSpace(args[0]))
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, sessionClarificationsBundle(response))
		},
	}
}

func newSessionClarifyAnswerCommand(deps commandDeps) *cobra.Command {
	var (
		choice  int
		choices string
		text    string
	)
	cmd := &cobra.Command{
		Use:   "answer <session-id> <request-id>",
		Short: "Answer one live session question",
		Args:  exactTwoNonBlankArgs(),
		Example: `  # Answer with the first offered choice
  compozy session clarify answer sess_123 req_123 --choice 1

  # Answer a multiple question with a set of choices
  compozy session clarify answer sess_123 req_123 --choices 1,3,5

  # Answer a multiple question with a set of choices and a note
  compozy session clarify answer sess_123 req_123 --choices 1,3 --text "and the docs"

  # Answer a free-text question
  compozy session clarify answer sess_123 req_123 --text "Use the staging workspace"`,
		RunE: func(cmd *cobra.Command, args []string) error {
			request, err := sessionClarificationAnswerRequest(cmd, choice, choices, text)
			if err != nil {
				return err
			}
			client, err := clientFromDeps(deps)
			if err != nil {
				return err
			}
			answer, err := client.AnswerSessionClarification(
				cmd.Context(),
				strings.TrimSpace(args[0]),
				strings.TrimSpace(args[1]),
				request,
			)
			if err != nil {
				return err
			}
			return writeCommandOutput(cmd, sessionClarificationAnswerBundle(answer))
		},
	}
	cmd.Flags().IntVar(&choice, sessionClarifyChoiceFlag, 0, "One-based choice number")
	cmd.Flags().StringVar(
		&choices,
		sessionClarifyChoicesFlag,
		"",
		"Comma-separated one-based choice numbers for a multiple question",
	)
	cmd.Flags().StringVar(&text, sessionClarifyTextFlag, "", "Free-text answer")
	return cmd
}

func sessionClarificationAnswerRequest(
	cmd *cobra.Command,
	choice int,
	choices string,
	text string,
) (ClarificationAnswerRequest, error) {
	hasChoice := cmd.Flags().Changed(sessionClarifyChoiceFlag)
	hasChoices := cmd.Flags().Changed(sessionClarifyChoicesFlag)
	hasText := cmd.Flags().Changed(sessionClarifyTextFlag)
	if hasChoice && (hasChoices || hasText) {
		return ClarificationAnswerRequest{}, errors.New(
			"cli: --choice cannot be combined with --choices or --text",
		)
	}
	if !hasChoice && !hasChoices && !hasText {
		return ClarificationAnswerRequest{}, errors.New(
			"cli: exactly one of --choice, --choices or --text is required",
		)
	}
	if hasChoice {
		if choice < 1 {
			return ClarificationAnswerRequest{}, errors.New("cli: --choice must be at least 1")
		}
		wireChoice := choice - 1
		return ClarificationAnswerRequest{ChoiceIndex: &wireChoice}, nil
	}
	if hasChoices {
		indices, err := parseClarifyChoiceSet(choices)
		if err != nil {
			return ClarificationAnswerRequest{}, err
		}
		request := ClarificationAnswerRequest{ChoiceIndices: indices}
		// A multiple question accepts a marked set with a free-text companion.
		// The daemon enforces the question's own ChoicesOnly rule.
		if hasText {
			trimmed := strings.TrimSpace(text)
			if trimmed == "" {
				return ClarificationAnswerRequest{}, errors.New("cli: --text cannot be blank")
			}
			request.Text = trimmed
		}
		return request, nil
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return ClarificationAnswerRequest{}, errors.New("cli: --text cannot be blank")
	}
	return ClarificationAnswerRequest{Text: text}, nil
}

// parseClarifyChoiceSet converts a comma-separated list of one-based choice
// numbers to the zero-based indices the API accepts.
func parseClarifyChoiceSet(raw string) ([]int, error) {
	parts := strings.Split(raw, ",")
	indices := make([]int, 0, len(parts))
	seen := make(map[int]struct{}, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, errors.New("cli: --choices must be a comma-separated list of numbers")
		}
		choice, err := strconv.Atoi(part)
		if err != nil {
			return nil, fmt.Errorf("cli: --choices values must be numbers: %q: %w", part, err)
		}
		if choice < 1 {
			return nil, errors.New("cli: --choices values are one-based and must be at least 1")
		}
		index := choice - 1
		if _, duplicate := seen[index]; duplicate {
			return nil, fmt.Errorf("cli: --choices repeats %d", choice)
		}
		seen[index] = struct{}{}
		indices = append(indices, index)
	}
	return indices, nil
}

func sessionClarificationsBundle(response ClarificationsRecord) outputBundle {
	return listBundle(
		response,
		response.Clarifications,
		"Pending Session Questions",
		[]string{"REQUEST ID", cliAgentHeader, "QUESTION", "CHOICES", "DEADLINE"},
		"clarifications",
		[]string{sessionRequestIDKey, "agent_name", "question", "choices", "deadline"},
		func(item ClarificationPendingRecord) []string {
			return []string{
				item.RequestID,
				item.AgentName,
				item.Question,
				stringOrDash(strings.Join(item.Choices, " | ")),
				stringOrDash(formatTimePtr(item.Deadline)),
			}
		},
		func(item ClarificationPendingRecord) []string {
			return []string{
				item.RequestID,
				item.AgentName,
				item.Question,
				strings.Join(item.Choices, " | "),
				formatTimePtr(item.Deadline),
			}
		},
	)
}

func sessionClarificationAnswerBundle(answer ClarificationAnswerRecord) outputBundle {
	return outputBundle{
		jsonValue: answer,
		human: func() (string, error) {
			return renderHumanSection("Session Question Answered", []keyValue{
				{Label: cliOutcomeValue, Value: stringOrDash(answer.Outcome)},
				{Label: "Request", Value: stringOrDash(answer.RequestID)},
				{Label: "Choice", Value: clarificationHumanChoice(answer)},
				{Label: "Text", Value: stringOrDash(answer.Text)},
				{Label: "Resolved Answer", Value: stringOrDash(answer.ResolvedAnswer)},
				{Label: "Fallback", Value: strconv.FormatBool(answer.Fallback)},
			}), nil
		},
		toon: func() (string, error) {
			return renderToonObject(
				"clarification_answer",
				[]string{
					cliOutcomeKey,
					sessionRequestIDKey,
					"choice",
					sessionClarifyChoicesFlag,
					sessionClarifyTextFlag,
					"resolved_answer",
					"fallback",
				},
				[]string{
					answer.Outcome,
					answer.RequestID,
					clarificationWireChoice(answer),
					clarificationWireChoices(answer),
					answer.Text,
					answer.ResolvedAnswer,
					strconv.FormatBool(answer.Fallback),
				},
			), nil
		},
	}
}

func clarificationHumanChoice(answer ClarificationAnswerRecord) string {
	if len(answer.ChoiceIndices) > 0 {
		values := make([]string, 0, len(answer.ChoiceIndices))
		for _, index := range answer.ChoiceIndices {
			values = append(values, strconv.Itoa(index+1))
		}
		return strings.Join(values, ", ")
	}
	if answer.Choice == nil {
		return "-"
	}
	return strconv.Itoa(*answer.Choice + 1)
}

func clarificationWireChoice(answer ClarificationAnswerRecord) string {
	if answer.Choice == nil {
		return ""
	}
	return strconv.Itoa(*answer.Choice)
}

func clarificationWireChoices(answer ClarificationAnswerRecord) string {
	if len(answer.ChoiceIndices) == 0 {
		return ""
	}
	values := make([]string, 0, len(answer.ChoiceIndices))
	for _, index := range answer.ChoiceIndices {
		values = append(values, strconv.Itoa(index))
	}
	return strings.Join(values, ",")
}
